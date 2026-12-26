package reader_test

import (
	"strings"
	"testing"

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

// v8 requires what Designer refuses, drops or reads as nothing when it is missing, so the step refuses a design/v5 file without it rather than carry it up: a Flow without steps or a step's at (taken/flows.go:276-279, 303-306), an emission without to or a leg's at (taken/flows.go:175-186), a Suite step without its request (taken/suites.go:116-119), a presentation without its widget (definitions/check.go:181-183), and a hexagon band without its roles, which Designer draws with no role in it (design/resolved.go:299-311).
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
		{"a hexagon band without roles", "roles", `{"apiVersion": "naywee/designer/design/v5", "kind": "Design", "metadata": {"id": "0b9d8c7e6f5a4b3c2d1e0f9a8b7c6d5e"}, "spec": {"board": {"display": {"hexagon": [{"label": "Core"}]}}}}`},
	} {
		_, err := step([]byte(c.file))
		if err == nil || !strings.Contains(err.Error(), "the step does not give a design/v6") || !strings.Contains(err.Error(), "missing property '"+c.missing+"'") {
			t.Errorf("%s: got %v, want the step to refuse it as no design/v6 file, missing %s", c.name, err, c.missing)
		}
	}
}
