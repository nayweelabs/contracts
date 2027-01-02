package reader_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"go.naywee.com/contracts/v2"
	"go.naywee.com/contracts/v2/reader"
)

// The design-file step refuses what Designer's check refuses, a label both annotates and traverses, and any file not on design/v5.
func TestUpgradeDesignFileV6Refuses(t *testing.T) {
	both := map[string]bool{"calls": true}
	step := reader.UpgradeDesignFileV6(strings.ToLower, both, both)
	link := `{"apiVersion": "naywee/designer/design/%s", "kind": "Link", "metadata": {"id": "0b9d8c7e6f5a4b3c2d1e0f9a8b7c6d5e", "name": "calls"}, "spec": {"from": "3f1c0a9e2b7d4c6a8e5f1b2d3c4a5e6f", "to": "7a2e9c1b4d6f8a0c2e4b6d8f0a1c3e5b", "label": "calls"}}`
	for _, c := range []struct{ form, says string }{
		{"v5", "both features.edges annotates and traverses"},
		{"v6", "not a design/v5 file"},
	} {
		_, err := step([]byte(strings.Replace(link, "%s", c.form, 1)))
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("a %s Link: got %v, want an error saying %q", c.form, err, c.says)
		}
	}
}

// v8 requires what Designer refuses, drops or reads as nothing when it is missing, so the step refuses a design/v5 file without it rather than carry it up, and v9 requires it too, so the v7 step refuses a design/v6 file without it and v9's schema a design/v7 one: a Flow without steps or a step's at (taken/flows.go:276-279, 303-306), an emission without to or a leg's at (taken/flows.go:175-186), a Suite step without its request (taken/suites.go:116-119), and a presentation without its widget (definitions/check.go:181-183). A hexagon band without roles is not refused: Designer draws it with no role in it (design/resolved.go:299-311).
func TestUpgradeDesignFileV6RefusesWhatV8Requires(t *testing.T) {
	head := `"apiVersion": "naywee/designer/design/v5", "metadata": {"id": "0b9d8c7e6f5a4b3c2d1e0f9a8b7c6d5e", "name": "one"}`
	block := "3f1c0a9e2b7d4c6a8e5f1b2d3c4a5e6f"
	cases := []struct{ name, missing, file string }{
		{"a Flow without steps", "steps", `{` + head + `, "kind": "Flow", "spec": {"entry": {"method": "GET", "path": "/loans"}}}`},
		{"a Flow step without at", "at", `{` + head + `, "kind": "Flow", "spec": {"entry": {"method": "GET", "path": "/loans"}, "steps": [{"id": "read", "phase": "handle"}]}}`},
		{"an emission without to", "to", `{` + head + `, "kind": "Flow", "spec": {"entry": {"method": "GET", "path": "/loans"}, "steps": [{"id": "read", "phase": "handle", "at": "` + block + `", "emits": [{"event": "loan.read"}]}]}}`},
		{"an emission leg without at", "at", `{` + head + `, "kind": "Flow", "spec": {"entry": {"method": "GET", "path": "/loans"}, "steps": [{"id": "read", "phase": "handle", "at": "` + block + `", "emits": [{"event": "loan.read", "to": [{}]}]}]}}`},
		{"a Suite without steps", "steps", `{` + head + `, "kind": "Suite", "spec": {}}`},
		{"a Suite step without a request", "request", `{` + head + `, "kind": "Suite", "spec": {"steps": [{}]}}`},
		{"a presentation without a widget", "widget", `{"apiVersion": "naywee/designer/design/v5", "kind": "Definitions", "metadata": {"id": "definitions"}, "spec": {"properties": {"status": {"label": "Status", "type": "text"}}, "presentations": {"status": {"property": "status"}}}}`},
	}
	for _, c := range cases {
		_, err := reader.UpgradeDesignFileV6(strings.ToLower, nil, nil)([]byte(c.file))
		if err == nil || !strings.Contains(err.Error(), "the step does not give a design/v6") || !strings.Contains(err.Error(), "missing property '"+c.missing+"'") {
			t.Errorf("v8, %s: got %v, want the step to refuse it as no design/v6 file, missing %s", c.name, err, c.missing)
		}
		v6 := strings.Replace(c.file, "design/v5", "design/v6", 1)
		_, err = reader.UpgradeDesignFileV7(nil, nil)([]byte(v6))
		if err == nil || !strings.Contains(err.Error(), "not a design/v6") || !strings.Contains(err.Error(), "missing property '"+c.missing+"'") {
			t.Errorf("v9, %s: got %v, want the v7 step to refuse it as no design/v6 file, missing %s", c.name, err, c.missing)
		}
		var kind struct{ Kind string }
		if err := json.Unmarshal([]byte(c.file), &kind); err != nil {
			t.Fatal(err)
		}
		_, to := reader.DesignFileSchemasV7(kind.Kind)
		err = contracts.Validate(to, []byte(strings.Replace(c.file, "design/v5", "design/v7", 1)))
		if err == nil || !strings.Contains(err.Error(), "missing property '"+c.missing+"'") {
			t.Errorf("v9, %s: got %v, want v9's schema to refuse it at design/v7, missing %s", c.name, err, c.missing)
		}
	}
}

// designLink is a design/v5 Link file with label and, when typ is not "", spec.type typ.
func designLink(label, typ string) []byte {
	spec := `"from": "3f1c0a9e2b7d4c6a8e5f1b2d3c4a5e6f", "to": "7a2e9c1b4d6f8a0c2e4b6d8f0a1c3e5b", "label": "` + label + `"`
	if typ != "" {
		spec += `, "type": "` + typ + `"`
	}
	return []byte(`{"apiVersion": "naywee/designer/design/v5", "kind": "Link", "metadata": {"id": "0b9d8c7e6f5a4b3c2d1e0f9a8b7c6d5e", "name": "one"}, "spec": {` + spec + `}}`)
}

// linkTypeOf is the spec.type a step writes on a Link file, "" for none.
func linkTypeOf(t *testing.T, file []byte) string {
	t.Helper()
	var doc struct {
		APIVersion string `json:"apiVersion"`
		Spec       struct {
			Type string `json:"type"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(file, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.APIVersion != "naywee/designer/design/v6" {
		t.Fatalf("apiVersion %q, want design/v6", doc.APIVersion)
	}
	return doc.Spec.Type
}

// The folded step writes each untyped Link's type from its label, folded with LabelKey in any case, and about when the label gives neither (D504); a written type is kept.
func TestUpgradeDesignFileV6FoldedWritesTheType(t *testing.T) {
	step := reader.UpgradeDesignFileV6Folded(map[string]bool{"reads": true, "καλεσ": true}, map[string]bool{"calls": true})
	for _, c := range []struct{ label, written, want string }{
		{"Reads", "", "about"},
		{"reads", "", "about"},
		{"ΚΑΛΕΣ", "", "about"},
		{"καλες", "", "about"},
		{"CALLS", "", "flow"},
		{"calls", "", "flow"},
		{"depends on", "", "about"},
		{"calls", "about", "about"},
		{"reads", "flow", "flow"},
		{"calls", "sends", "flow"},
		{"depends on", "sends", "about"},
	} {
		got, err := step(designLink(c.label, c.written))
		if err != nil {
			t.Errorf("label %q, type %q: %v", c.label, c.written, err)
			continue
		}
		if typ := linkTypeOf(t, got); typ != c.want {
			t.Errorf("label %q, type %q: wrote %q, want %q", c.label, c.written, typ, c.want)
		}
	}
}

// The folded step folds the features.edges keys too, so a raw key matches a label in another case, and the caller's maps stay as they are.
func TestUpgradeDesignFileV6FoldedFoldsTheKeys(t *testing.T) {
	annotates, traverses := map[string]bool{"Reads": true}, map[string]bool{"Calls": true, "ΚΑΛΕΣ": true}
	step := reader.UpgradeDesignFileV6Folded(annotates, traverses)
	for _, c := range []struct{ label, want string }{
		{"reads", "about"},
		{"READS", "about"},
		{"calls", "flow"},
		{"καλεσ", "flow"},
	} {
		got, err := step(designLink(c.label, ""))
		if err != nil {
			t.Errorf("label %q: %v", c.label, err)
			continue
		}
		if typ := linkTypeOf(t, got); typ != c.want {
			t.Errorf("label %q: wrote %q, want %q", c.label, typ, c.want)
		}
	}
	if len(annotates) != 1 || !annotates["Reads"] || len(traverses) != 2 || !traverses["Calls"] || !traverses["ΚΑΛΕΣ"] {
		t.Errorf("the caller's maps changed: %v, %v", annotates, traverses)
	}
}

// The folded step refuses a label in both features.edges readings, in any case.
func TestUpgradeDesignFileV6FoldedRefusesBoth(t *testing.T) {
	both := map[string]bool{"calls": true}
	_, err := reader.UpgradeDesignFileV6Folded(both, both)(designLink("Calls", ""))
	if err == nil || !strings.Contains(err.Error(), "both features.edges annotates and traverses") {
		t.Errorf("got %v, want an error saying the label is in both", err)
	}
}

// The old step behaves as before: a label that gives neither leaves the Link untyped, and its fold is the one it is given.
func TestUpgradeDesignFileV6KeepsItsBehaviour(t *testing.T) {
	step := reader.UpgradeDesignFileV6(strings.ToLower, map[string]bool{"reads": true}, map[string]bool{"calls": true})
	for _, c := range []struct{ label, want string }{
		{"depends on", ""},
		{"Reads", "about"},
		{"CALLS", "flow"},
	} {
		got, err := step(designLink(c.label, ""))
		if err != nil {
			t.Errorf("label %q: %v", c.label, err)
			continue
		}
		if typ := linkTypeOf(t, got); typ != c.want {
			t.Errorf("label %q: wrote %q, want %q", c.label, typ, c.want)
		}
	}
}

// designWithInspector is designer/v6's design-file sample, a design/v5 Design file, with spec.board.ui.inspector set to inspector.
func designWithInspector(t *testing.T, inspector string) []byte {
	t.Helper()
	text, err := contracts.FS.ReadFile("designer/v6/samples/design-file.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(text, &doc); err != nil {
		t.Fatal(err)
	}
	var sections any
	if err := json.Unmarshal([]byte(inspector), &sections); err != nil {
		t.Fatal(err)
	}
	doc["spec"].(map[string]any)["board"].(map[string]any)["ui"].(map[string]any)["inspector"] = sections
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// checkDropsInspectorWord runs the noted step on a Design file with inspector, and checks it gives a design/v6 file whose inspector is want, with notes, sorted, for the dropped words.
func checkDropsInspectorWord(t *testing.T, inspector, want string, notes []string) {
	t.Helper()
	got, heard, err := reader.UpgradeDesignFileV6Noted(nil, nil)(designWithInspector(t, inspector))
	if err != nil {
		t.Fatalf("the step refused the design: %v", err)
	}
	if err := contracts.Validate("designer/v8/design-file.schema.json", got); err != nil {
		t.Fatalf("the step's file is no design/v6 Design file: %v", err)
	}
	var doc struct {
		APIVersion string `json:"apiVersion"`
		Spec       struct {
			Board struct {
				UI struct {
					Inspector json.RawMessage `json:"inspector"`
				} `json:"ui"`
			} `json:"board"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(got, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.APIVersion != "naywee/designer/design/v6" {
		t.Errorf("apiVersion %q, want design/v6", doc.APIVersion)
	}
	var gotInspector, wantInspector any
	if err := json.Unmarshal(doc.Spec.Board.UI.Inspector, &gotInspector); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &wantInspector); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotInspector, wantInspector) {
		t.Errorf("inspector %s, want %s", doc.Spec.Board.UI.Inspector, want)
	}
	if !reflect.DeepEqual(heard, notes) {
		t.Errorf("notes %q, want %q", heard, notes)
	}
}

// Designer v11.1.0+ wrote description into a kind's inspector, which design/v5 and design/v6 both refuse; the step drops it, in a list or a tab, and notes each one with its kind (D659).
func TestUpgradeDesignFileV6DropsInspectorDescription(t *testing.T) {
	checkDropsInspectorWord(t,
		`{"default": ["values", "description", "links"], "block": {"fields": ["description", "values"], "links": ["links"]}}`,
		`{"default": ["values", "links"], "block": {"fields": ["values"], "links": ["links"]}}`,
		[]string{
			`spec.board.ui.inspector.block.fields: dropped "description"`,
			`spec.board.ui.inspector.default: dropped "description"`,
		})
}

// Any other word that is no inspector section is dropped and noted the same way, and a design with none is carried over without a note.
func TestUpgradeDesignFileV6DropsUnknownInspectorWord(t *testing.T) {
	checkDropsInspectorWord(t,
		`{"risk": {"drawn": ["labels", "summary"]}}`,
		`{"risk": {"drawn": ["labels"]}}`,
		[]string{`spec.board.ui.inspector.risk.drawn: dropped "summary"`})
	checkDropsInspectorWord(t, `{"default": ["values"]}`, `{"default": ["values"]}`, nil)
}

// Only a word is dropped: anything else in an inspector list is still refused by design/v5.
func TestUpgradeDesignFileV6RefusesInspectorNonWord(t *testing.T) {
	_, _, err := reader.UpgradeDesignFileV6Noted(nil, nil)(designWithInspector(t, `{"default": ["values", 7]}`))
	if err == nil || !strings.Contains(err.Error(), "not a design/v5 Design file") {
		t.Errorf("got %v, want the step to refuse it as no design/v5 Design file", err)
	}
}

// definitionsWith is a design/v5 Definitions file whose spec.schemas is schemas, as JSON.
func definitionsWith(schemas string) []byte {
	return []byte(`{"apiVersion": "naywee/designer/design/v5", "kind": "Definitions", "metadata": {"id": "definitions"}, "spec": {"schemas": ` + schemas + `}}`)
}

// The design/v5 schema refuses a spec.schemas entry with no class and no properties, but v5 Designer took one that amends a built-in kind with a name prefix, such as a recolour, so the step takes it and carries it over unchanged, as design/v6 allows it.
func TestUpgradeDesignFileV6KeepsBuiltinRecolours(t *testing.T) {
	palette := `{"palette": {"fill": "warn-soft", "border": "warn", "text": "ink"}}`
	for _, kind := range []string{"Risk", "Block", "Request"} {
		got, err := reader.UpgradeDesignFileV6Folded(nil, nil)(definitionsWith(`{"` + kind + `": ` + palette + `}`))
		if err != nil {
			t.Errorf("a recoloured %s: %v", kind, err)
			continue
		}
		var doc struct {
			APIVersion string `json:"apiVersion"`
			Spec       struct {
				Schemas map[string]any `json:"schemas"`
			} `json:"spec"`
		}
		if err := json.Unmarshal(got, &doc); err != nil {
			t.Fatal(err)
		}
		var want map[string]any
		if err := json.Unmarshal([]byte(palette), &want); err != nil {
			t.Fatal(err)
		}
		if doc.APIVersion != "naywee/designer/design/v6" || len(doc.Spec.Schemas) != 1 || !reflect.DeepEqual(doc.Spec.Schemas[kind], want) {
			t.Errorf("a recoloured %s: got %s, want it on design/v6 unchanged", kind, got)
		}
	}
}

// Every other entry missing class or properties is refused as before: a kind the design adds, Design, which is no recolourable kind, and a built-in kind's entry that gives only one of the two, even next to a recolour the step takes.
func TestUpgradeDesignFileV6RefusesOtherSchemasAsBefore(t *testing.T) {
	recolour := `"Risk": {"palette": {"fill": "warn-soft", "border": "warn", "text": "ink"}}`
	for _, c := range []struct{ name, schemas, says string }{
		{"a kind the design adds", `{"Loan": {"palette": {"fill": "warn-soft", "border": "warn", "text": "ink"}}}`, "at '/spec/schemas/Loan': missing properties 'class', 'properties'"},
		{"a kind the design adds, next to a recolour", `{` + recolour + `, "Loan": {"namePrefix": "LN"}}`, "at '/spec/schemas/Loan': missing properties 'class', 'properties'"},
		{"a recolour-only Design", `{"Design": {"palette": {"fill": "warn-soft", "border": "warn", "text": "ink"}}}`, "at '/spec/schemas/Design': missing properties 'class', 'properties'"},
		{"a built-in kind with class but no properties", `{"Risk": {"class": "finding"}}`, "at '/spec/schemas/Risk': missing property 'properties'"},
		{"a built-in kind with properties but no class", `{"Risk": {"properties": []}}`, "at '/spec/schemas/Risk': missing property 'class'"},
	} {
		_, err := reader.UpgradeDesignFileV6Folded(nil, nil)(definitionsWith(c.schemas))
		if err == nil || !strings.Contains(err.Error(), "not a design/v5 Definitions file") || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: got %v, want it refused as no design/v5 file, saying %q", c.name, err, c.says)
		}
	}
}

// A designer/v9 rule takes Designer's own actions under then.product, bound by the productActions anchor each root that reaches a rule carries, and nothing else there; the shared reader reads each such root.
func TestDesignFileV7RulesTakeDesignersOwnActions(t *testing.T) {
	const head = `{"apiVersion": "naywee/designer/design/v7", "kind": "Definitions", "metadata": {"id": "definitions"}, "spec": {"rules": [{"id": "quiet", "description": "d", "given": "Group", "when": "always", "then": `
	for _, c := range []struct {
		name, then string
		ok         bool
	}{
		{"onBlock", `{"product": {"onBlock": "hidden"}}`, true},
		{"looks as properties", `{"product": {"looks": {"padding": "wide"}}}`, true},
		{"a key Designer has not", `{"product": {"stamp": "sold out"}}`, false},
		{"a word for onBlock", `{"product": {"onBlock": "maybe"}}`, false},
	} {
		err := contracts.Validate("designer/v9/definitions-file.schema.json", []byte(head+c.then+`}]}}`))
		if (err == nil) != c.ok {
			t.Errorf("%s: got %v, want accepted %v", c.name, err, c.ok)
		}
	}
	for _, root := range []string{"designer/v9/definitions-file.schema.json", "designer/v9/config.schema.json", "designer/v10alpha1/definitions-file.schema.json", "designer/v10alpha1/config.schema.json"} {
		if _, err := reader.Load(root); err != nil {
			t.Errorf("%s: %v", root, err)
		}
	}
}

// The design-file step to design/v7 moves definitions.yml's rules by the design's 7.3 table and refuses one it cannot say with its reason code; every other file only takes the form.
func TestUpgradeDesignFileV7MovesRules(t *testing.T) {
	step := reader.UpgradeDesignFileV7(reader.Findings{"Blocker": true}, map[string]bool{"Card": true})
	const head = `{"apiVersion": "naywee/designer/design/v6", "kind": "Definitions", "metadata": {"id": "definitions"}, "spec": {"rules": [`
	got, err := step([]byte(head + `{"id": "held", "description": "d", "given": {"kind": "Card"}, "when": {"linkedBy": {"kind": "Blocker", "settled": false}}, "then": {"onBlock": "hidden"}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Thing.links.about.Blocker[settled=false]"`, `"when": "always"`, `"product": {`, `"naywee/designer/design/v7"`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("the moved file has no %s:\n%s", want, got)
		}
	}
	_, err = step([]byte(head + `{"id": "held", "description": "d", "given": "*", "when": {"linkedBy": {"kind": "Lamp"}}, "then": {}}]}}`))
	var refusal *contracts.RuleRefused
	if !errors.As(err, &refusal) || refusal.Code != "linked_kind" {
		t.Errorf("a linkedBy of a kind the step does not know: got %v, want a RuleRefused with code linked_kind", err)
	}
	if _, err := step([]byte(`{"apiVersion": "naywee/designer/design/v7", "kind": "Component", "metadata": {"id": "8a5da52ed126447d359e70c05721a8aa", "name": "api"}}`)); err == nil || !strings.Contains(err.Error(), "not a design/v6 file") {
		t.Errorf("a design/v7 file: got %v, want it refused as not design/v6", err)
	}
}
