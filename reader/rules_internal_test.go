package reader

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"go.naywee.com/contracts/v2"
)

// The notify rules' words and defaults are mankit/v7 app-config's: each key's default there, its display kinds' enum and the place words its placeWord names, so the two cannot drift.
func TestNotifyTablesMatchMankitV7AppConfig(t *testing.T) {
	text, err := contracts.FS.ReadFile("mankit/v7/app-config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Defs struct {
			Spec struct {
				Properties map[string]struct {
					Default any `json:"default"`
				} `json:"properties"`
			} `json:"spec"`
			DisplayKind struct {
				Enum []any `json:"enum"`
			} `json:"displayKind"`
			PlaceWord struct {
				Description string `json:"description"`
			} `json:"placeWord"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(text, &doc); err != nil {
		t.Fatal(err)
	}
	defaults := map[string]string{}
	for key, p := range doc.Defs.Spec.Properties {
		if v, ok := p.Default.(string); ok && strings.HasPrefix(key, "notify.") {
			defaults[key] = v
		}
	}
	if !maps.Equal(defaults, notifyDefaults) {
		t.Errorf("notifyDefaults %v, app-config's notify defaults %v", notifyDefaults, defaults)
	}
	var kinds []string
	for _, v := range doc.Defs.DisplayKind.Enum {
		if s, ok := v.(string); ok {
			kinds = append(kinds, s)
		}
	}
	if !slices.Equal(kinds, notifyKinds) {
		t.Errorf("notifyKinds %v, app-config's displayKind %v", notifyKinds, kinds)
	}
	_, words, ok := strings.Cut(doc.Defs.PlaceWord.Description, "Known words: ")
	words, _, _ = strings.Cut(words, ".")
	if places := strings.Split(words, ", "); !ok || !slices.Equal(places, notifyPlaces) {
		t.Errorf("notifyPlaces %v, app-config's placeWord names %q", notifyPlaces, words)
	}
}
