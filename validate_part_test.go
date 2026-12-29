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

func TestARefusedValueIsNamedByWhatItsSchemaSays(t *testing.T) {
	schema := `{"title": "Box", "properties": {
		"colour": {"title": "Colour name", "type": "string", "pattern": "^[a-z]+$"},
		"fill": {"$ref": "#/$defs/colorName"},
		"border-width": {"$ref": "#/$defs/width"},
		"look": {"oneOf": [{"type": "number"}, {"title": "Icon name", "type": "string", "pattern": "^[a-z]+$"}]},
		"edges": {"items": {"$ref": "#/$defs/colorName"}},
		"steps": {"$ref": "#/$defs/stepList"}
	}, "$defs": {
		"stepList": {"type": "array", "items": {"enum": ["go", "stop"]}},
		"colorName": {"pattern": "^[a-z]+$"},
		"width": {"title": "Border width", "allOf": [{"enum": ["thin", "normal", "thick"]}]}
	}}`
	for _, c := range []struct{ name, doc, location, keyword, message string }{
		{"the failing schema's title", `{"colour":"Not A Colour"}`, "/colour", "pattern", "'Not A Colour' is not a colour name"},
		{"the $defs name it came from", `{"fill":"Red"}`, "/fill", "pattern", "'Red' is not a color name"},
		{"a title around the failing schema, with choices", `{"border-width":"thik"}`, "/border-width", "enum", "'thik' is not a border width ('thin', 'normal', 'thick')"},
		{"a oneOf branch's title", `{"look":"Not An Icon"}`, "/look", "pattern", "'Not An Icon' is not an icon name"},
		{"a list item by its item schema", `{"edges":["red","Blue"]}`, "/edges/1", "pattern", "'Blue' is not a color name"},
		{"an item of a list reached by $ref, by its list's key", `{"steps":["run"]}`, "/steps/0", "enum", "'run' is not allowed for steps ('go', 'stop')"},
	} {
		assertOneFailure(t, c.name, schema, c.doc, contracts.Failure{Location: c.location, Keyword: c.keyword, Message: c.message})
	}
}

func TestARefusedValueWithoutASchemaNounIsNamedByItsPlace(t *testing.T) {
	schema := `{"title": "Box", "properties": {
		"lineStyle": {"pattern": "^[a-z]+$"},
		"shade": {"enum": ["a", "b", "c", "d", "e", "f", "g", "h", "i"]},
		"tags": {"items": {"pattern": "^[a-z]+$"}},
		"pair": {"prefixItems": [{"const": "from"}]},
		"kind": {"const": "Box"},
		"size": {"enum": [1, true, null, "", "null"]},
		"colours": {"additionalProperties": {"pattern": "^#[0-9a-f]{6}$"}},
		"days": {"patternProperties": {"^[0-9]+$": {"const": "open"}}},
		"on_fail": {"$ref": "#/$defs/onFail"},
		"when": {"$ref": "#/$defs/ruleWhen"}
	}, "$defs": {"onFail": {"enum": ["stop", "continue"]}, "ruleWhen": {"const": "*"}}}`
	for _, c := range []struct{ name, doc, location, keyword, message string }{
		{"a property by its key as written", `{"lineStyle":"Dotted"}`, "/lineStyle", "pattern", "'Dotted' is not allowed for lineStyle"},
		{"no choices past 8", `{"shade":"z"}`, "/shade", "enum", "'z' is not allowed for shade"},
		{"a list item by its list", `{"tags":["ok","Not Ok"]}`, "/tags/1", "pattern", "'Not Ok' is not allowed for tags"},
		{"a prefix item by its list", `{"pair":["to"]}`, "/pair/0", "const", "'to' is not allowed for pair ('from')"},
		{"const", `{"kind":"Circle"}`, "/kind", "const", "'Circle' is not allowed for kind ('Box')"},
		{"values that are not strings stay bare", `{"size":2}`, "/size", "enum", "2 is not allowed for size (1, true, null, '', 'null')"},
		{"a $defs entry named after its property", `{"on_fail":"go"}`, "/on_fail", "enum", "'go' is not allowed for on_fail ('stop', 'continue')"},
		{"a $defs entry ending in its property's name", `{"when":"now"}`, "/when", "const", "'now' is not allowed for when ('*')"},
		{"a map entry the user named", `{"colours":{"dark":"green"}}`, "/colours/dark", "pattern", "'green' is not allowed here"},
		{"a number as a map key", `{"days":{"2024":"shut"}}`, "/days/2024", "const", "'shut' is not allowed here ('open')"},
	} {
		assertOneFailure(t, c.name, schema, c.doc, contracts.Failure{Location: c.location, Keyword: c.keyword, Message: c.message})
	}
	assertOneFailure(t, "the whole document", `{"title": "Box", "pattern": "^[a-z]+$"}`, `"X"`, contracts.Failure{Location: "", Keyword: "pattern", Message: "'X' is not allowed here"})
}

func TestARefusedValueIsEscapedAndCut(t *testing.T) {
	schema := `{"properties": {"name": {"pattern": "^[a-z]+$"}}}`
	long := strings.Repeat("X", 70)
	for _, c := range []struct{ name, value, message string }{
		{"quotes and a line break", `"it's \"x\"\nline2\u001b[31m"`, `'it\'s "x"\nline2\x1b[31m' is not allowed for name`},
		{"a long value", `"` + long + `"`, "'" + strings.Repeat("X", 60) + "…' is not allowed for name"},
	} {
		assertOneFailure(t, c.name, schema, `{"name":`+c.value+`}`, contracts.Failure{Location: "/name", Keyword: "pattern", Message: c.message})
	}
}

func TestARealSchemaNamesAValueByItsDefinition(t *testing.T) {
	doc, err := os.ReadFile("testdata/bad/designer/v3/design-file/focus-by-name.json")
	if err != nil {
		t.Fatal(err)
	}
	err = contracts.Validate("designer/v3/design-file.schema.json", doc)
	var invalid *contracts.Invalid
	if !errors.As(err, &invalid) || len(invalid.Failures) != 1 || invalid.Failures[0].Message != "'BLK-1' is not a resource id" {
		t.Errorf("got %v %+v, want 'BLK-1' is not a resource id", err, invalid)
	}
}

func TestTheDesignerBadCasesKeepOneFailureInPlainWords(t *testing.T) {
	want := map[string]string{
		"config/label-text-neither-quoted-nor-a-name.json": "'two words' is not allowed for text",
		"definitions-file/color-not-hex.json":              "'green' is not allowed for dark",
		"definitions-file/lowercase-name-prefix.json":      "'bk-' is not allowed for namePrefix",
		"definitions-file/register-unknown-source.json":    "'name' is not allowed for from ('id', 'title', 'severity', 'where', 'prose')",
		"definitions-file/unknown-feature-type.json":       "'button' is not allowed for type ('check', 'panel', 'reading', 'concept')",
		"definitions-file/unknown-property-type.json":      "'timestamp' is not allowed for type ('text', 'enum', 'list', 'markdown', 'code', 'flag', 'number', 'date')",
		"definitions-file/wrong-kind.json":                 "'Design' is not allowed for kind ('Definitions')",
		"design-file/focus-by-name.json":                   "'BLK-1' is not a resource id",
		"design-file/unknown-layout.json":                  "'grid' is not allowed for layout ('rows', 'hexagon')",
		"design-file/unknown-part.json":                    "'colour' is not allowed for parts",
		"design-file/wrong-kind.json":                      "'Definitions' is not allowed for kind ('Design')",
	}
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
			if message, ok := want[k+"/"+filepath.Base(file)]; ok && invalid.Failures[0].Message != message {
				t.Errorf("%s: got %q, want %q", file, invalid.Failures[0].Message, message)
			}
		}
	}
}

// assertOneFailure checks that doc fails schema with want alone.
func assertOneFailure(t *testing.T, name, schema, doc string, want contracts.Failure) {
	t.Helper()
	err := contracts.ValidateInline(schema, []byte(doc))
	var invalid *contracts.Invalid
	if !errors.As(err, &invalid) || len(invalid.Failures) != 1 || invalid.Failures[0] != want {
		t.Errorf("%s: got %v %+v, want only %+v", name, err, invalid, want)
	}
}

// Only a built-in kind's key may leave its class out, to amend that kind; a kind the design adds needs its class, properties and namePrefix, no kind may write design/v2's idPrefix, and a palette gives fill, border and text, as Designer refuses them otherwise (src/cli/internal/definitions/check.go:202-208, 262-274, 614-618).
func TestADesignsOwnKindNeedsItsClass(t *testing.T) {
	const spec = "designer/v8/definitions-file.schema.json#/properties/spec"
	for _, c := range []struct {
		doc  string
		good bool
	}{
		{`{"schemas":{"Block":{}}}`, true},
		{`{"schemas":{"Block":{"class":"action","properties":[]}}}`, false},
		{`{"schemas":{"Block":{"class":"action","properties":[],"namePrefix":"BLK"}}}`, true},
		{`{"schemas":{"Design":{"class":"structure","properties":[]}}}`, true},
		{`{"schemas":{"Block":{"class":"action"}}}`, false},
		{`{"schemas":{"Cart":{"label":"Cart"}}}`, false},
		{`{"schemas":{"Cart":{"label":"Cart","properties":[]}}}`, false},
		{`{"schemas":{"Cart":{"class":"action","properties":[]}}}`, false},
		{`{"schemas":{"Cart":{"class":"action","properties":[],"namePrefix":"CRT"}}}`, true},
		{`{"schemas":{"Block":{"idPrefix":"X"}}}`, false},
		{`{"schemas":{"Block":{"palette":1}}}`, false},
		{`{"schemas":{"Block":{"palette":{"fill":"a","border":"b"}}}}`, false},
		{`{"schemas":{"Block":{"palette":{"fill":"a","border":"b","text":"c"}}}}`, true},
		{`{"schemas":{"Cart":{"class":"action","properties":[],"namePrefix":"CRT","idPrefix":"X"}}}`, false},
	} {
		if err := contracts.Validate(spec, []byte(c.doc)); (err == nil) != c.good {
			t.Errorf("%s: got %v, want good %v", c.doc, err, c.good)
		}
	}
}
