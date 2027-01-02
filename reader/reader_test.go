package reader_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.naywee.com/contracts/v2"
	"go.naywee.com/contracts/v2/reader"
)

// testSchema is the schema at root, read from the schema files in testdata/<folder>, each by its $id.
func testSchema(t *testing.T, folder, root string) *reader.Schema {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join("testdata", folder, "*.schema.json"))
	schemas := map[string]json.RawMessage{}
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var head struct {
			ID string `json:"$id"`
		}
		if err := json.Unmarshal(text, &head); err != nil {
			t.Fatal(err)
		}
		schemas[head.ID] = text
	}
	s, err := reader.New(root, schemas)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const thingSchema = "https://example.test/reader/thing/v2/thing.schema.json"

// findingR1 says r1 is the one finding.
var findingR1 = reader.Around{Findings: map[string]bool{"r1": true}}

// upFromV1 is a tiny upgrade step from example/thing/v1, whose size was small when missing, to v2, whose size is medium when missing: the step writes v1's default out (G-CODE-9 bullet 5).
func upFromV1(old []byte) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(old, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = "example/thing/v2"
	if _, ok := doc["size"]; !ok {
		doc["size"] = "small"
	}
	return json.Marshal(doc)
}

func sameJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A thing of the newest version is filled from its own schema's markers, in every value it holds and through $ref, allOf and if/then; a written field is kept as written.
func TestFillNewestVersion(t *testing.T) {
	s := testSchema(t, "thing", thingSchema)
	for _, c := range []struct {
		name, thing, want string
		around            reader.Around
	}{
		{
			"every marker, a finding at the link's from",
			`{"apiVersion":"example/thing/v2","kind":"Box","parts":[{"name":"a"}],"link":{"from":"r1","to":"b1"}}`,
			`{"apiVersion":"example/thing/v2","kind":"Box","size":"medium","parts":[{"name":"a","count":1}],"link":{"from":"r1","to":"b1","type":"about"},"width":10}`,
			findingR1,
		},
		{
			"no finding at the link's ends gives it no type",
			`{"apiVersion":"example/thing/v2","kind":"Box","link":{"from":"a1","to":"b1"}}`,
			`{"apiVersion":"example/thing/v2","kind":"Box","size":"medium","link":{"from":"a1","to":"b1"},"width":10}`,
			findingR1,
		},
		{
			"a then holds only when its if does",
			`{"apiVersion":"example/thing/v2","kind":"Note"}`,
			`{"apiVersion":"example/thing/v2","kind":"Note","size":"medium"}`,
			reader.Around{},
		},
		{
			"written fields are kept as written",
			`{"apiVersion":"example/thing/v2","kind":"Box","size":"large","labels":["x"],"note":"n","style":{"border":"thick"},"width":3,"link":{"from":"r1","to":"b1","type":"flow"}}`,
			`{"apiVersion":"example/thing/v2","kind":"Box","size":"large","labels":["x"],"note":"n","style":{"border":"thick"},"width":3,"link":{"from":"r1","to":"b1","type":"flow"}}`,
			findingR1,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.Fill([]byte(c.thing), nil, c.around)
			if err != nil {
				t.Fatal(err)
			}
			sameJSON(t, got, c.want)
		})
	}
}

// A field x-missing: none marks stays missing, as missing and none mean the same, so no object is built from its children's defaults; inside a present object or list entry the defaults apply.
func TestFillLeavesNoneMissing(t *testing.T) {
	s := testSchema(t, "thing", thingSchema)
	for _, c := range []struct{ name, thing, want string }{
		{"a missing style stays missing", `{"apiVersion":"example/thing/v2","kind":"Note","size":"large"}`, `{"apiVersion":"example/thing/v2","kind":"Note","size":"large"}`},
		{"a present style takes its border", `{"apiVersion":"example/thing/v2","kind":"Note","size":"large","style":{}}`, `{"apiVersion":"example/thing/v2","kind":"Note","size":"large","style":{"border":"thin"}}`},
		{"a present list entry takes its count", `{"apiVersion":"example/thing/v2","kind":"Note","size":"large","labels":[],"parts":[{"name":"a"}]}`, `{"apiVersion":"example/thing/v2","kind":"Note","size":"large","labels":[],"parts":[{"name":"a","count":1}]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.Fill([]byte(c.thing), nil, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			sameJSON(t, got, c.want)
		})
	}
}

// A thing of an older version is read through its upgrade step, so it keeps its old default; the bytes given stay as they are.
func TestFillOlderVersionThroughItsStep(t *testing.T) {
	s := testSchema(t, "thing", thingSchema)
	old := []byte(`{"apiVersion":"example/thing/v1","kind":"Note"}`)
	kept := bytes.Clone(old)
	got, err := s.Fill(old, upFromV1, reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, `{"apiVersion":"example/thing/v2","kind":"Note","size":"small"}`)
	if !bytes.Equal(old, kept) {
		t.Errorf("the old thing changed: %s", old)
	}
}

// Full gives each missing field with a value, by its pointer, and none that x-missing: none leaves out; a thing given them reads the same as before.
func TestFullGivesTheFieldsToWrite(t *testing.T) {
	s := testSchema(t, "thing", thingSchema)
	thing := `{"apiVersion":"example/thing/v2","kind":"Box","parts":[{"name":"a"}],"link":{"from":"r1","to":"b1"}}`
	add, err := s.Full([]byte(thing), findingR1)
	if err != nil {
		t.Fatal(err)
	}
	want := []reader.Field{
		{Pointer: "/link/type", Value: "about"},
		{Pointer: "/parts/0/count", Value: json.Number("1")},
		{Pointer: "/size", Value: "medium"},
		{Pointer: "/width", Value: json.Number("10")},
	}
	if !reflect.DeepEqual(add, want) {
		t.Fatalf("got %#v\nwant %#v", add, want)
	}

	var doc map[string]any
	_ = json.Unmarshal([]byte(thing), &doc)
	doc["link"].(map[string]any)["type"] = "about"
	doc["parts"].([]any)[0].(map[string]any)["count"] = 1
	doc["size"], doc["width"] = "medium", 10
	written, _ := json.Marshal(doc)
	before, _ := s.Fill([]byte(thing), nil, findingR1)
	after, err := s.Fill(written, nil, findingR1)
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, after, string(before))
	if again, err := s.Full(written, findingR1); err != nil || len(again) != 0 {
		t.Errorf("a full thing gives %v, %v", again, err)
	}
}

// MoveUp puts an old thing through its step, so a default that differs is written out, and gives what Full gives the moved thing; a step the newest schema refuses, or none, is an error.
func TestMoveUp(t *testing.T) {
	s := testSchema(t, "thing", thingSchema)
	old := []byte(`{"apiVersion":"example/thing/v1","kind":"Box"}`)
	moved, add, err := s.MoveUp(old, upFromV1, reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, moved, `{"apiVersion":"example/thing/v2","kind":"Box","size":"small"}`)
	if want := []reader.Field{{Pointer: "/width", Value: json.Number("10")}}; !reflect.DeepEqual(add, want) {
		t.Errorf("add %#v, want %#v", add, want)
	}

	keepsV1 := func(old []byte) ([]byte, error) { return old, nil }
	if _, _, err := s.MoveUp(old, keepsV1, reader.Around{}); err == nil || !strings.Contains(err.Error(), "newest schema") {
		t.Errorf("a step that keeps v1 gave %v", err)
	}
	if _, _, err := s.MoveUp(old, nil, reader.Around{}); err == nil {
		t.Error("move up with no step gave no error")
	}
}

// Setting a field to the value it already reads as, written or by its default, changes nothing, so the command writes nothing.
func TestChangesOnlyForAnotherValue(t *testing.T) {
	s := testSchema(t, "thing", thingSchema)
	thing := []byte(`{"apiVersion":"example/thing/v2","kind":"Box","width":3,"link":{"from":"r1","to":"b1"}}`)
	old := []byte(`{"apiVersion":"example/thing/v1","kind":"Note"}`)
	for _, c := range []struct {
		name    string
		thing   []byte
		up      reader.Step
		pointer string
		value   any
		changes bool
	}{
		{"a link at a finding already reads as about", thing, nil, "/link/type", "about", false},
		{"flow changes it", thing, nil, "/link/type", "flow", true},
		{"a missing size already reads as medium", thing, nil, "/size", "medium", false},
		{"large changes it", thing, nil, "/size", "large", true},
		{"a written width is the same number", thing, nil, "/width", 3, false},
		{"a field with no value reads as none, so a note changes it", thing, nil, "/note", "n", true},
		{"an old thing reads with its old default", old, upFromV1, "/size", "small", false},
		{"so the new default changes it", old, upFromV1, "/size", "medium", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.Changes(c.thing, c.up, c.pointer, c.value, findingR1)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.changes {
				t.Errorf("changes %v, want %v", got, c.changes)
			}
		})
	}
}

// An x-default naming no rule in contracts is an error, never a guess.
func TestFillRefusesAnUnknownRule(t *testing.T) {
	s := testSchema(t, "unknown-rule", "https://example.test/reader/unknown-rule/thing.schema.json")
	if _, err := s.Fill([]byte(`{}`), nil, reader.Around{}); err == nil || !strings.Contains(err.Error(), "link-type-by-label") {
		t.Errorf("got %v", err)
	}
}

// Load reads a schema of contracts with what it reaches; designer/v7 has no markers, so nothing is filled.
func TestLoadFromContracts(t *testing.T) {
	s, err := reader.Load("designer/v7/defs.schema.json#/$defs/link")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Fill([]byte(`{"from":"a","to":"b"}`), nil, findingR1)
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, `{"from":"a","to":"b"}`)
}

// shopSchema is the test product shop's rule schema (D638), read with rule-kit/v3's closure: shop refers to rule-kit/v3's rule by $ref and gives its own actions' shape under the productActions $dynamicAnchor.
func shopSchema(t *testing.T) *reader.Schema {
	t.Helper()
	_, schemas, err := contracts.Closure("rule-kit/v3/rule.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join("..", "testdata", "rule-kit", "v3", "product-actions", "shop-rule.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	const shop = "https://schemas.naywee.com/testdata/shop/rule.schema.json"
	schemas[shop] = text
	s, err := reader.New(shop, schemas)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// valueAt is the value at a JSON pointer's tokens in the JSON text got.
func valueAt(t *testing.T, got []byte, tokens ...any) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(got, &v); err != nil {
		t.Fatal(err)
	}
	for _, k := range tokens {
		switch k := k.(type) {
		case string:
			v = v.(map[string]any)[k]
		case int:
			v = v.([]any)[k]
		}
	}
	return v
}

// A product's own action reads with the product's shape, bound from the root's dynamic scope: notify beside it keeps its default, and the product action's own default is filled, in the list form and in the map form; Same and Changes read them the same way.
func TestFillReadsAProductsOwnActions(t *testing.T) {
	s := shopSchema(t)
	const head = `{"apiVersion":"naywee/rule-kit/rule/v3","kind":"Rule","metadata":{"id":"r"},"spec":{"given":"Card","when":"onCreate","then":`
	for _, c := range []struct {
		name, then, filled string
		notify, product    []any
	}{
		{"in a list", `[{"notify":{"text":"hi"}},{"product":{"stamp":"sold out"}}]`, `[{"notify":{"text":"hi","as":"info"}},{"product":{"stamp":"sold out","shelf":"front"}}]`, []any{0, "notify"}, []any{1, "product"}},
		{"in the map", `{"notify":{"text":"hi"},"product":{"stamp":"sold out"}}`, `{"notify":{"text":"hi","as":"info"},"product":{"stamp":"sold out","shelf":"front"}}`, []any{"notify"}, []any{"product"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			thing := []byte(head + c.then + `}}`)
			got, err := s.Fill(thing, nil, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			at := func(path []any, key string) any {
				return valueAt(t, got, append(append([]any{"spec", "then"}, path...), key)...)
			}
			if as := at(c.notify, "as"); as != "info" {
				t.Errorf("notify as %v, want info", as)
			}
			if shelf := at(c.product, "shelf"); shelf != "front" {
				t.Errorf("product shelf %v, want front", shelf)
			}
			same, err := s.Same(thing, []byte(head+c.filled+`}}`), reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			if !same {
				t.Error("the rule and the rule with its defaults written do not read the same")
			}
			pointer := func(path []any, key string) string {
				p := "/spec/then"
				for _, k := range append(path, key) {
					p += "/" + fmt.Sprint(k)
				}
				return p
			}
			for _, set := range []struct {
				pointer string
				value   any
				changes bool
			}{
				{pointer(c.notify, "as"), "info", false},
				{pointer(c.notify, "as"), "warning", true},
				{pointer(c.product, "shelf"), "front", false},
				{pointer(c.product, "shelf"), "back", true},
			} {
				changes, err := s.Changes(thing, nil, set.pointer, set.value, reader.Around{})
				if err != nil {
					t.Fatal(err)
				}
				if changes != set.changes {
					t.Errorf("%s set to %v: changes %v, want %v", set.pointer, set.value, changes, set.changes)
				}
			}
		})
	}
}

// A filled value the schema refuses at that point is never given: a not refuses label on the kind Design, so its default fills none there, while any other kind still takes it.
func TestFillGivesNoValueItsSchemaRefuses(t *testing.T) {
	s := testSchema(t, "not", "https://example.test/reader/not/thing.schema.json")
	for _, c := range []struct {
		kind  string
		given bool
	}{{"Design", false}, {"Block", true}} {
		t.Run(c.kind, func(t *testing.T) {
			thing := []byte(`{"kind":"` + c.kind + `","metadata":{}}`)
			filled, err := s.Fill(thing, nil, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			if got := bytes.Contains(filled, []byte(`"label":"plain"`)); got != c.given {
				t.Errorf("Fill gives %s", filled)
			}
			add, err := s.Full(thing, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			if got := len(add) == 1 && add[0].Pointer == "/metadata/label"; got != c.given {
				t.Errorf("Full gives %v", add)
			}
		})
	}
}

// designer/v8 and v9 give a resource's name no default (resourceName refuses an id-shaped name, and a name nobody gives is a counter made when the resource is): Fill and Full never give a name, design.yml and definitions.yml take none, and a resource's file with no name is refused.
func TestDesignerV8V9NameHasNoDefault(t *testing.T) {
	cases := []struct {
		name, schema, thing string
		valid               bool
	}{
		{"a design file", "designer/v8/design-file.schema.json", `{"apiVersion":"naywee/designer/design/v6","kind":"Design","metadata":{"id":"shop"}}`, true},
		{"a definitions file", "designer/v8/definitions-file.schema.json", `{"apiVersion":"naywee/designer/design/v6","kind":"Definitions","metadata":{"id":"definitions"}}`, true},
		{"a block", "designer/v8/defs.schema.json#/$defs/document", `{"apiVersion":"naywee/designer/design/v6","kind":"Block","metadata":{"id":"0e26162d7dca515e3238f80e7eea946f"}}`, false},
		{"a look", "designer/v8/look-file.schema.json", `{"apiVersion":"naywee/designer/design/v6","kind":"Look","metadata":{"id":"5d2a8c1e7f3b4a6d9e0c2b4f6a8d1e3c"},"spec":{"base":"kind-risk"}}`, false},
	}
	form := map[string]string{"v8": "design/v6", "v9": "design/v7", "v10alpha1": "design/v8alpha1"}
	for _, v := range []string{"v8", "v9", "v10alpha1"} {
		for _, c := range cases {
			t.Run(v+"/"+c.name, func(t *testing.T) {
				schema := strings.Replace(c.schema, "designer/v8/", "designer/"+v+"/", 1)
				thing := []byte(strings.Replace(c.thing, "design/v6", form[v], 1))
				err := contracts.Validate(schema, thing)
				if (err == nil) != c.valid || (!c.valid && !strings.Contains(err.Error(), "missing property 'name'")) {
					t.Errorf("valid %v, want %v, refused for a missing name: %v", err == nil, c.valid, err)
				}
				s, err := reader.Load(schema)
				if err != nil {
					t.Fatal(err)
				}
				filled, err := s.Fill(thing, nil, reader.Around{})
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(filled, []byte(`"name"`)) {
					t.Errorf("Fill gives %s", filled)
				}
				add, err := s.Full(thing, reader.Around{})
				if err != nil {
					t.Fatal(err)
				}
				for _, f := range add {
					if f.Pointer == "/metadata/name" {
						t.Errorf("Full gives %v", f)
					}
				}
			})
		}
	}
}

// inlineSchema is the schema at the root of the first of docs, each schema file's text by its $id, read with New.
func inlineSchema(docs ...string) (*reader.Schema, error) {
	schemas := map[string]json.RawMessage{}
	root := ""
	for _, text := range docs {
		var head struct {
			ID string `json:"$id"`
		}
		if err := json.Unmarshal([]byte(text), &head); err != nil {
			return nil, err
		}
		if root == "" {
			root = head.ID
		}
		schemas[head.ID] = json.RawMessage(text)
	}
	return reader.New(root, schemas)
}

// A $dynamicAnchor in a file between the root and the $dynamicRef is read nowhere, so New refuses it and names it, where the same anchor in the root's file, or as the default home beside its $dynamicRef, reads (D638), the $dynamicRef naming it by the fragment, its file's name or its full address; one written inside an enum, const, examples or default value is data, never an anchor.
func TestNewRefusesAnAnchorReadNowhere(t *testing.T) {
	const kit = `{"$id":"https://example.test/reader/anchor/kit.schema.json","properties":{"act":{"$dynamicRef":"#acts"}},"$defs":{"acts":{"$dynamicAnchor":"acts","not":{}}}}`
	const between = `{"$id":"https://example.test/reader/anchor/between.schema.json","$ref":"kit.schema.json","$defs":{"acts":{"$dynamicAnchor":"acts","type":"object"}}}`
	const decoy = `{"$id":"https://example.test/reader/anchor/between.schema.json","$ref":"kit.schema.json","$defs":{"acts":{"enum":[{"$dynamicAnchor":"acts"}],"const":{"$dynamicAnchor":"acts"},"examples":[{"$dynamicAnchor":"acts"}],"default":{"$dynamicAnchor":"acts"}}}}`
	const root = `{"$id":"https://example.test/reader/anchor/root.schema.json","$ref":"between.schema.json"}`
	const kitNamed = `{"$id":"https://example.test/reader/anchor/kit.schema.json","properties":{"act":{"$dynamicRef":"kit.schema.json#acts"},"also":{"$dynamicRef":"https://example.test/reader/anchor/kit.schema.json#acts"}},"$defs":{"acts":{"$dynamicAnchor":"acts","not":{}}}}`
	const rootWithIt = `{"$id":"https://example.test/reader/anchor/root.schema.json","$ref":"between.schema.json","$defs":{"acts":{"$dynamicAnchor":"acts","type":"object"}}}`
	for _, c := range []struct {
		name   string
		docs   []string
		refuse bool
	}{
		{"between the root and the $dynamicRef", []string{root, between, kit}, true},
		{"in the root's file too", []string{rootWithIt, between, kit}, false},
		{"only the default home beside its $dynamicRef", []string{root, decoy, kit}, false},
		{"the default home named by its file's name or full address", []string{root, decoy, kitNamed}, false},
		{"between the root and a $dynamicRef that names its own file", []string{root, between, kitNamed}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := inlineSchema(c.docs...)
			if c.refuse {
				if err == nil || !strings.Contains(err.Error(), "between.schema.json") || !strings.Contains(err.Error(), "acts") {
					t.Errorf("got %v, want an error naming between.schema.json and acts", err)
				}
				return
			}
			if err != nil {
				t.Errorf("got %v", err)
			}
		})
	}
}

// A plain $ref "#name" names an $anchor, never a $dynamicAnchor of the same name, and an anchor written inside an enum, const, examples or default value is data, never the schema a $ref names.
func TestRefNamesOnlyAPlainAnchor(t *testing.T) {
	s, err := inlineSchema(`{"$id":"https://example.test/reader/anchor/plain.schema.json","type":"object","properties":{"size":{"$ref":"#size"}},
		"$defs":{"a":{"$dynamicAnchor":"size","default":"dynamic"},"b":{"const":{"$anchor":"size","default":"const"},"enum":[{"$anchor":"size","default":"enum"}],"examples":[{"$anchor":"size","default":"examples"}],"default":{"$anchor":"size","default":"default"}},"c":{"$anchor":"size","default":"plain"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Fill([]byte(`{}`), nil, reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, `{"size":"plain"}`)
}

// Load gets every schema a fragment $ref's file needs: mankit's notice refers to a part of question/v2, whose file refers to envelope/v3, and Fill compiles the notice's branches with them.
func TestLoadFillsANoticeThroughAFragmentRef(t *testing.T) {
	for _, version := range []string{"v5", "v7"} {
		t.Run(version, func(t *testing.T) {
			s, err := reader.Load("mankit/" + version + "/notice.schema.json")
			if err != nil {
				t.Fatal(err)
			}
			sample, err := os.ReadFile(filepath.Join("..", "mankit", version, "samples", "notice.json"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Fill(sample, nil, reader.Around{}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The x-nw- markers read as their old names do, and the x-nw- notes change no reading: a note's value is data, so an anchor written in it is none.
func TestFillReadsTheNwNames(t *testing.T) {
	s := testSchema(t, "nw-names", "https://example.test/reader/nw-names/thing.schema.json")
	got, err := s.Fill([]byte(`{"links":[{"from":"r1","to":"b"}]}`), nil, findingR1)
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, `{"size":"medium","links":[{"from":"r1","to":"b","type":"about"}]}`)
}

// The config/v1 settings files carry the x-nw- names only (D900): each sample reads with its defaults, its rules' values and its none fields left out, a key written null read as missing.
func TestFillConfigV1Samples(t *testing.T) {
	for _, c := range []struct {
		app  string
		want map[string]any
	}{
		{"mankit", map[string]any{
			"theme": "nord", "background": "auto", "confirm": nil, "commands": nil, "features": nil,
			"queue.wait": "45s", "queue.limit": "2m0s",
			"notify.as.info.show": "standard", "notify.as.harvest.show": "toast",
			"notify.arrange.undo.place": "top-center", "notify.arrange.undo.time": "15s",
			"retention.events.days": float64(14), "retention.logs.days": float64(90), "retention.logs.size-mb": float64(1000),
		}},
		{"designer", map[string]any{
			"theme": nil, "background": nil, "commands": nil, "confirm": nil,
			"features":   map[string]any{"off": []any{"export"}},
			"queue.wait": "30s", "queue.limit": "2m0s",
			"projects_home": "/home/sam/designs",
			"projects": []any{
				map[string]any{"name": "shop", "path": "/home/ada/src/shop"},
				map[string]any{"name": "garden", "path": "/home/ada/src/garden"},
			},
			"retention.events.days": float64(60), "retention.events.size-mb": float64(200),
			"retention.logs.days": float64(90), "retention.logs.size-mb": float64(500),
			"notify.as.question.show": "question", "notify.as.success.show": "toast", "notify.as.info.show": "toast",
			"notify.as.warning.show": "standard", "notify.as.error.show": "standard", "notify.as.fallback": "warning",
			"notify.question.place": "center", "notify.standard.place": "bottom-right",
			"notify.toast.place": "top-right", "notify.toast.time": "10s",
			"notify.arrange.undo.kind": "toast", "notify.arrange.undo.place": "top-right", "notify.arrange.undo.time": "10s",
		}},
	} {
		t.Run(c.app, func(t *testing.T) {
			s, err := reader.Load(c.app + "/config/v1/config.schema.json")
			if err != nil {
				t.Fatal(err)
			}
			sample, err := os.ReadFile(filepath.Join("..", c.app, "config", "v1", "samples", "config.json"))
			if err != nil {
				t.Fatal(err)
			}
			got, err := s.Fill(sample, nil, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			// a nil want is a key left out, as every key written null is taken out first
			for key, want := range c.want {
				if v := valueAt(t, got, "spec", key); !reflect.DeepEqual(v, want) {
					t.Errorf("%s: got %v, want %v", key, v, want)
				}
			}
		})
	}
}
