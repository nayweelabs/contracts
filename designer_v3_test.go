package contracts_test

import (
	"encoding/json"
	"os"
	"testing"
)

// A feature's requires names kinds, so the definitions sample must name kinds its own schemas declare.
func TestTheDefinitionsSampleRequiresDeclaredKinds(t *testing.T) {
	raw, err := os.ReadFile("designer/v3/samples/definitions-file.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Spec struct {
			Schemas  map[string]any `json:"schemas"`
			Features map[string]struct {
				Requires []string `json:"requires"`
			} `json:"features"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Spec.Features) == 0 {
		t.Fatal("the sample has no feature")
	}
	for name, feature := range file.Spec.Features {
		for _, kind := range feature.Requires {
			if _, ok := file.Spec.Schemas[kind]; !ok {
				t.Errorf("feature %s requires %q, which is no kind the sample declares", name, kind)
			}
		}
	}
}
