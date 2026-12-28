package reader_test

import (
	"errors"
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

// v8 requires what Designer refuses, drops or reads as nothing when it is missing, so the step refuses a design/v5 file without it rather than carry it up: a Flow without steps or a step's at (taken/flows.go:276-279, 303-306), an emission without to or a leg's at (taken/flows.go:175-186), a Suite step without its request (taken/suites.go:116-119), and a presentation without its widget (definitions/check.go:181-183). A hexagon band without roles is not refused: Designer draws it with no role in it (design/resolved.go:299-311).
func TestUpgradeDesignFileV6RefusesWhatV8Requires(t *testing.T) {
	step := reader.UpgradeDesignFileV6(strings.ToLower, nil, nil)
	head := `"apiVersion": "naywee/designer/design/v5", "metadata": {"id": "0b9d8c7e6f5a4b3c2d1e0f9a8b7c6d5e", "name": "one"}`
	block := "3f1c0a9e2b7d4c6a8e5f1b2d3c4a5e6f"
	for _, c := range []struct{ name, missing, file string }{
		{"a Flow without steps", "steps", `{` + head + `, "kind": "Flow", "spec": {"entry": {"method": "GET", "path": "/loans"}}}`},
		{"a Flow step without at", "at", `{` + head + `, "kind": "Flow", "spec": {"entry": {"method": "GET", "path": "/loans"}, "steps": [{"id": "read", "phase": "handle"}]}}`},
		{"an emission without to", "to", `{` + head + `, "kind": "Flow", "spec": {"entry": {"method": "GET", "path": "/loans"}, "steps": [{"id": "read", "phase": "handle", "at": "` + block + `", "emits": [{"event": "loan.read"}]}]}}`},
		{"an emission leg without at", "at", `{` + head + `, "kind": "Flow", "spec": {"entry": {"method": "GET", "path": "/loans"}, "steps": [{"id": "read", "phase": "handle", "at": "` + block + `", "emits": [{"event": "loan.read", "to": [{}]}]}]}}`},
		{"a Suite without steps", "steps", `{` + head + `, "kind": "Suite", "spec": {}}`},
		{"a Suite step without a request", "request", `{` + head + `, "kind": "Suite", "spec": {"steps": [{}]}}`},
		{"a presentation without a widget", "widget", `{"apiVersion": "naywee/designer/design/v5", "kind": "Definitions", "metadata": {"id": "definitions"}, "spec": {"properties": {"status": {"label": "Status", "type": "text"}}, "presentations": {"status": {"property": "status"}}}}`},
	} {
		_, err := step([]byte(c.file))
		if err == nil || !strings.Contains(err.Error(), "the step does not give a design/v6") || !strings.Contains(err.Error(), "missing property '"+c.missing+"'") {
			t.Errorf("%s: got %v, want the step to refuse it as no design/v6 file, missing %s", c.name, err, c.missing)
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
	for _, root := range []string{"designer/v9/definitions-file.schema.json", "designer/v9/config.schema.json"} {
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
