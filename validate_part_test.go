package contracts_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"go.naywee.com/contracts/v2"
)

const documentPart = "designer/v3/defs.schema.json#/$defs/document"

func TestValidateTakesAPartOfASchema(t *testing.T) {
	doc := []byte(`{"apiVersion":"naywee/designer/design/v3","kind":"Note","metadata":{"id":"0123456789abcdef0123456789abcdef","name":"a-note","title":"A note"}}`)
	if err := contracts.Validate(documentPart, doc); err != nil {
		t.Fatalf("a good document was refused: %v", err)
	}
}

func TestValidateListsEachFailureWithItsLocation(t *testing.T) {
	doc := []byte(`{"apiVersion":"naywee/designer/design/v3","kind":"Note","metadata":{"id":"","tags":["ok",7]},"colour":"blue"}`)
	err := contracts.Validate(documentPart, doc)
	var invalid *contracts.Invalid
	if !errors.As(err, &invalid) {
		t.Fatalf("got %v, want an *Invalid", err)
	}
	at := map[string]bool{}
	for _, f := range invalid.Failures {
		if f.Message == "" {
			t.Errorf("a failure at %q has no message", f.Location)
		}
		at[f.Location] = true
	}
	for _, want := range []string{"/colour", "/metadata/id", "/metadata/tags/1"} {
		if !at[want] {
			t.Errorf("no failure at %q in %+v", want, invalid.Failures)
		}
	}
}

func TestValidateKeepsTheValidatorsOwnError(t *testing.T) {
	err := contracts.Validate(documentPart, []byte(`{}`))
	var cause *jsonschema.ValidationError
	if !errors.As(err, &cause) {
		t.Fatalf("got %v, want the validator's own error inside", err)
	}
	if err.Error() != cause.Error() {
		t.Errorf("the text changed: %q, want %q", err.Error(), cause.Error())
	}
}

func TestValidateNamesAFragmentThatNamesNothing(t *testing.T) {
	err := contracts.Validate("designer/v3/defs.schema.json#/$defs/nothing", []byte(`{}`))
	var invalid *contracts.Invalid
	if err == nil || errors.As(err, &invalid) || !strings.Contains(err.Error(), "/$defs/nothing") {
		t.Fatalf("got %v, want an error naming the fragment", err)
	}
}

func TestValidateGivesOneFailurePerExtraKeyWithItsKeyword(t *testing.T) {
	doc := []byte(`{"apiVersion":"naywee/designer/design/v3","kind":"Note","metadata":{"id":"0123456789abcdef0123456789abcdef","name":"a-note","title":"A note"},"extra1":1,"extra2":2}`)
	err := contracts.Validate(documentPart, doc)
	var invalid *contracts.Invalid
	if !errors.As(err, &invalid) {
		t.Fatalf("got %v, want an *Invalid", err)
	}
	want := map[string]bool{"/extra1": true, "/extra2": true}
	for _, f := range invalid.Failures {
		if !want[f.Location] || f.Keyword != "additionalProperties" {
			t.Errorf("unexpected failure %+v", f)
		}
		delete(want, f.Location)
	}
	if len(want) > 0 {
		t.Errorf("no failure at %v in %+v", want, invalid.Failures)
	}
}

func TestValidateNamesTheKeywordOfEachFailure(t *testing.T) {
	err := contracts.Validate(documentPart, []byte(`{"apiVersion":"naywee/designer/design/v3","kind":"Note"}`))
	var invalid *contracts.Invalid
	if !errors.As(err, &invalid) || len(invalid.Failures) != 1 || invalid.Failures[0].Keyword != "required" {
		t.Fatalf("got %v, want one failure of keyword required", err)
	}
}

func TestTheKeywordIsTheKeywordItselfNotItsArgument(t *testing.T) {
	for _, c := range []struct{ path, doc, keyword string }{
		{"designer/v3/defs.schema.json#/$defs/written", `{"event":"updated","file":"a/b.yml","before":null,"after":null,"id":"x"}`, "dependentRequired"},
		{"designer/v3/defs.schema.json#/$defs/projectName", `".."`, "not"},
	} {
		err := contracts.Validate(c.path, []byte(c.doc))
		var invalid *contracts.Invalid
		if !errors.As(err, &invalid) || len(invalid.Failures) != 1 || invalid.Failures[0].Keyword != c.keyword {
			t.Errorf("%s: got %v %+v, want one failure of keyword %s", c.path, err, invalid, c.keyword)
		}
	}
}

func TestAFragmentThatIsNotASchemaIsRefusedByName(t *testing.T) {
	for _, p := range []string{"designer/v3/defs.schema.json#/$defs", "designer/v3/defs.schema.json#/$defs/document/properties"} {
		err := contracts.Validate(p, []byte(`42`))
		var invalid *contracts.Invalid
		if err == nil || errors.As(err, &invalid) || !strings.Contains(err.Error(), "is not a schema") {
			t.Errorf("Validate(%s): got %v, want it refused as not a schema", p, err)
		}
		if _, _, err := contracts.Closure(p); err == nil || !strings.Contains(err.Error(), "is not a schema") {
			t.Errorf("Closure(%s): got %v, want it refused as not a schema", p, err)
		}
	}
}

func TestAFailureLocationEscapesTildeAndSlash(t *testing.T) {
	err := contracts.Validate("designer/v3/board.schema.json#/allOf/1/properties/data/properties/layoutPages", []byte(`{"a/b~c":"","ok":"x"}`))
	var invalid *contracts.Invalid
	if !errors.As(err, &invalid) {
		t.Fatalf("got %v, want an *Invalid", err)
	}
	if len(invalid.Failures) != 1 || invalid.Failures[0].Location != "/a~1b~0c" || invalid.Failures[0].Keyword != "minLength" {
		t.Errorf("got %+v, want one minLength failure at /a~1b~0c", invalid.Failures)
	}
}

func TestAnInvalidMadeOutsideValidateStillReads(t *testing.T) {
	var cause *jsonschema.ValidationError
	for _, e := range []*contracts.Invalid{{}, {Failures: []contracts.Failure{{Location: "/a", Keyword: "type", Message: "got number, want string"}}}} {
		if e.Error() == "" || errors.As(e, &cause) {
			t.Errorf("%+v: text %q, cause %v", e, e.Error(), cause)
		}
	}
}

func TestAKeyUnevaluatedPropertiesRefusesIsNamedOnlyWhenNothingElseFails(t *testing.T) {
	const appConfig = "designer/v3/app-config.schema.json"
	doc := func(spec string) []byte {
		return []byte(`{"apiVersion":"naywee/designer/config/v1","kind":"Config","metadata":{"id":"designer"},"spec":{"theme":"nord",` + spec + `}}`)
	}
	for _, c := range []struct {
		name, spec        string
		location, keyword string
	}{
		{"bad value", `"background":"purple"`, "/spec/background", "enum"},
		{"unknown key", `"colour":"red"`, "/spec/colour", "unevaluatedProperties"},
		{"both", `"background":"purple","colour":"red"`, "/spec/background", "enum"},
	} {
		err := contracts.Validate(appConfig, doc(c.spec))
		var invalid *contracts.Invalid
		if !errors.As(err, &invalid) || len(invalid.Failures) != 1 || invalid.Failures[0].Location != c.location || invalid.Failures[0].Keyword != c.keyword {
			t.Errorf("%s: got %v %+v, want one %s failure at %s", c.name, err, invalid, c.keyword, c.location)
		}
	}
}

func TestUnevaluatedFailuresAloneAreNamedInnermostSortedAndOnce(t *testing.T) {
	const schema = `{
		"properties": {
			"nested": {"allOf": [{"properties": {"inner": {"allOf": [{"properties": {"a": {}, "b": {}}}], "unevaluatedProperties": false}}}], "unevaluatedProperties": false},
			"list": {"prefixItems": [{}, {}], "unevaluatedItems": false},
			"twice": {"allOf": [{"$ref": "#/$defs/closed"}, {"$ref": "#/$defs/closed"}]}
		},
		"$defs": {"closed": {"properties": {"name": {"type": "string"}}, "additionalProperties": false}}
	}`
	for _, c := range []struct {
		name, doc string
		want      []contracts.Failure
	}{
		{"nested", `{"nested":{"inner":{"a":1,"b":"s","c":0}}}`, []contracts.Failure{{Location: "/nested/inner/c", Keyword: "unevaluatedProperties"}}},
		{"items", `{"list":[1,2,3]}`, []contracts.Failure{{Location: "/list/2", Keyword: "unevaluatedItems"}}},
		{"sorted", `{"nested":{"inner":{"a":1,"z":0,"m":0,"c":0}}}`, []contracts.Failure{
			{Location: "/nested/inner/c", Keyword: "unevaluatedProperties"},
			{Location: "/nested/inner/m", Keyword: "unevaluatedProperties"},
			{Location: "/nested/inner/z", Keyword: "unevaluatedProperties"},
		}},
		{"once", `{"twice":{"name":1}}`, []contracts.Failure{{Location: "/twice/name", Keyword: "type"}}},
	} {
		for range 5 {
			err := contracts.ValidateInline(schema, []byte(c.doc))
			var invalid *contracts.Invalid
			if !errors.As(err, &invalid) {
				t.Fatalf("%s: got %v, want an *Invalid", c.name, err)
			}
			var got []contracts.Failure
			for _, f := range invalid.Failures {
				got = append(got, contracts.Failure{Location: f.Location, Keyword: f.Keyword})
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("%s: got %+v, want %+v", c.name, got, c.want)
			}
		}
	}
}

func TestAPropertyNamedLikeTheKeywordIsNotTakenForIt(t *testing.T) {
	const schema = `{"properties": {"unevaluatedItems": false, "properties": {"unevaluatedProperties": false}}}`
	for _, c := range []struct{ doc, location, keyword string }{
		{`{"unevaluatedItems":1}`, "/unevaluatedItems", ""},
		{`{"properties":{"unevaluatedProperties":1}}`, "/properties/unevaluatedProperties", "unevaluatedProperties"},
	} {
		err := contracts.ValidateInline(schema, []byte(c.doc))
		var invalid *contracts.Invalid
		if !errors.As(err, &invalid) || len(invalid.Failures) != 1 || invalid.Failures[0].Location != c.location || invalid.Failures[0].Keyword != c.keyword {
			t.Errorf("%s: got %v %+v, want one %q failure at %s", c.doc, err, invalid, c.keyword, c.location)
		}
	}
}

func TestAFailedOneOfOrAnyOfNamesOnlyWhatIsWrongInside(t *testing.T) {
	const branches = `[{"$ref": "#/$defs/name"}, {"$ref": "#/$defs/fields"}, {"type": "array"}]`
	const defs = `"$defs": {"name": {"type": "string", "pattern": "^[a-z]+$"}, "fields": {"type": "object", "properties": {"tint": {"type": "string", "pattern": "^[a-z]+$"}}}}`
	for _, of := range []string{"oneOf", "anyOf"} {
		schema := `{"properties": {"look": {"` + of + `": ` + branches + `}}, ` + defs + `}`
		for _, c := range []struct {
			name, doc string
			want      []contracts.Failure
		}{
			{"bad field", `{"look":{"tint":"Not Lowercase"}}`, []contracts.Failure{{Location: "/look/tint", Keyword: "pattern"}}},
			{"field of a wrong type", `{"look":{"tint":7}}`, []contracts.Failure{{Location: "/look/tint", Keyword: "type"}}},
			{"bad name", `{"look":"Not Lowercase"}`, []contracts.Failure{{Location: "/look", Keyword: "pattern"}}},
			{"no branch's type", `{"look":7}`, []contracts.Failure{{Location: "/look", Keyword: "type", Message: "got number, want string, object or array"}}},
		} {
			err := contracts.ValidateInline(schema, []byte(c.doc))
			var invalid *contracts.Invalid
			if !errors.As(err, &invalid) {
				t.Fatalf("%s %s: got %v, want an *Invalid", of, c.name, err)
			}
			var got []contracts.Failure
			for i, f := range invalid.Failures {
				if i < len(c.want) && c.want[i].Message == "" {
					f.Message = ""
				}
				got = append(got, f)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("%s %s: got %+v, want %+v", of, c.name, got, c.want)
			}
		}
	}
}

func TestAOneOfInsideAnAnyOfNamesOnlyWhatIsWrongInside(t *testing.T) {
	const schema = `{"anyOf": [{"oneOf": [{"type": "string"}, {"type": "array"}]}, {"type": "object", "properties": {"size": {"type": "string"}}}]}`
	for _, c := range []struct {
		name, doc string
		want      contracts.Failure
	}{
		{"bad field", `{"size":1}`, contracts.Failure{Location: "/size", Keyword: "type", Message: "got number, want string"}},
		{"no branch's type", `true`, contracts.Failure{Location: "", Keyword: "type", Message: "got boolean, want string, array or object"}},
	} {
		err := contracts.ValidateInline(schema, []byte(c.doc))
		var invalid *contracts.Invalid
		if !errors.As(err, &invalid) || len(invalid.Failures) != 1 || invalid.Failures[0] != c.want {
			t.Errorf("%s: got %v %+v, want only %+v", c.name, err, invalid, c.want)
		}
	}
}

func TestAKeyAOneOfBranchLeavesUnevaluatedIsNamedPastTheOtherBranchesType(t *testing.T) {
	const schema = `{"oneOf": [{"type": "string"}, {"type": "object", "properties": {"size": {}}, "unevaluatedProperties": false}]}`
	err := contracts.ValidateInline(schema, []byte(`{"size":1,"shade":2}`))
	var invalid *contracts.Invalid
	if !errors.As(err, &invalid) || len(invalid.Failures) != 1 || invalid.Failures[0].Location != "/shade" || invalid.Failures[0].Keyword != "unevaluatedProperties" {
		t.Errorf("got %v %+v, want one unevaluatedProperties failure at /shade", err, invalid)
	}
}

func TestAOneOfMatchedTwiceIsStillNamed(t *testing.T) {
	err := contracts.ValidateInline(`{"oneOf": [{"type": "string"}, {"maxLength": 3}]}`, []byte(`"ab"`))
	var invalid *contracts.Invalid
	if !errors.As(err, &invalid) || len(invalid.Failures) != 1 || invalid.Failures[0].Keyword != "oneOf" || invalid.Failures[0].Location != "" {
		t.Errorf("got %v %+v, want one oneOf failure at the top", err, invalid)
	}
}

func TestARefusedValueIsNamedByWhatItShouldBe(t *testing.T) {
	const defs = `"$defs": {
		"width": {"title": "Border width", "allOf": [{"enum": ["thin", "normal", "thick"]}]},
		"shade": {"enum": ["a", "b", "c", "d", "e", "f", "g", "h", "i"]}
	}`
	schema := `{"title": "Box", "properties": {
		"colour": {"title": "Colour name", "type": "string", "pattern": "^[a-z]+$"},
		"border-width": {"$ref": "#/$defs/width"},
		"lineStyle": {"pattern": "^[a-z]+$"},
		"shade": {"$ref": "#/$defs/shade"},
		"tags": {"items": {"pattern": "^[a-z]+$"}},
		"kind": {"const": "Box"},
		"": {"pattern": "^[a-z]+$"}
	}, ` + defs + `}`
	for _, c := range []struct{ name, doc, location, keyword, message string }{
		{"pattern with a title", `{"colour":"Not A Colour"}`, "/colour", "pattern", "'Not A Colour' is not a colour name"},
		{"enum with its definition's title and choices", `{"border-width":"thik"}`, "/border-width", "enum", "'thik' is not a border width (thin, normal, thick)"},
		{"pattern named by its key", `{"lineStyle":"Dotted"}`, "/lineStyle", "pattern", "'Dotted' is not a line style"},
		{"enum with too many choices to list", `{"shade":"z"}`, "/shade", "enum", "'z' is not a shade"},
		{"list item named by its list", `{"tags":["ok","Not Ok"]}`, "/tags/1", "pattern", "'Not Ok' is not a tag"},
		{"const", `{"kind":"Circle"}`, "/kind", "const", "'Circle' is not a kind (Box)"},
		{"value that is not a string", `{"border-width":2}`, "/border-width", "enum", "'2' is not a border width (thin, normal, thick)"},
		{"key without words", `{"":"X"}`, "/", "pattern", "'X' is not an allowed value"},
	} {
		err := contracts.ValidateInline(schema, []byte(c.doc))
		var invalid *contracts.Invalid
		want := contracts.Failure{Location: c.location, Keyword: c.keyword, Message: c.message}
		if !errors.As(err, &invalid) || len(invalid.Failures) != 1 || invalid.Failures[0] != want {
			t.Errorf("%s: got %v %+v, want only %+v", c.name, err, invalid, want)
		}
	}
}

func TestTheDesignerBadCasesKeepOneFailureInPlainWords(t *testing.T) {
	for _, k := range []string{"config", "definitions-file", "design-file", "layout-file"} {
		cases, _ := filepath.Glob("testdata/bad/designer/v3/" + k + "/*.json")
		if len(cases) == 0 {
			t.Fatalf("no bad %s cases", k)
		}
		for _, file := range cases {
			doc, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			err = contracts.Validate("designer/v3/"+k+".schema.json", doc)
			var invalid *contracts.Invalid
			if !errors.As(err, &invalid) || len(invalid.Failures) != 1 {
				t.Errorf("%s: got %v %+v, want one failure", file, err, invalid)
				continue
			}
			if f := invalid.Failures[0]; slices.Contains([]string{"pattern", "enum", "const"}, f.Keyword) && !strings.Contains(f.Message, "' is not a") {
				t.Errorf("%s: %q is not in plain words", file, f.Message)
			}
		}
	}
}
