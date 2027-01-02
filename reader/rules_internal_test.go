package reader

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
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

// saysEmptyIsMissing is how a schema's description says a key written empty (null) reads the same as left out, in each wording the schemas use, matched within the whole description, so a dotted key such as queue.wait between the two parts hides nothing.
var saysEmptyIsMissing = regexp.MustCompile(`(?is)empty \(null\).*(read as left out|reads the same as missing|takes its default)|reads an empty one as left out`)

// emptyIsMissing is every schema file whose descriptions say a key written empty reads as left out, and no other, so a new schema that says so cannot be missed.
func TestEmptyIsMissingMatchesTheDescriptions(t *testing.T) {
	var says []string
	err := fs.WalkDir(contracts.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".schema.json") {
			return err
		}
		text, err := contracts.FS.ReadFile(p)
		if err != nil {
			return err
		}
		var doc any
		if err := json.Unmarshal(text, &doc); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if id, _ := doc.(map[string]any)["$id"].(string); describes(doc, saysEmptyIsMissing) {
			says = append(says, id)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range says {
		if !slices.Contains(emptyIsMissing, id) {
			t.Errorf("%s says a key written empty (null) reads as left out, but is not in emptyIsMissing", id)
		}
	}
	for _, id := range emptyIsMissing {
		if !slices.Contains(says, id) {
			t.Errorf("%s is in emptyIsMissing, but no description in it says a key written empty (null) reads as left out", id)
		}
	}
}

// describes is whether a description anywhere in the schema v matches re.
func describes(v any, re *regexp.Regexp) bool {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if s, ok := x.(string); ok && k == "description" && re.MatchString(s) {
				return true
			}
			if describes(x, re) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(t, func(x any) bool { return describes(x, re) })
	}
	return false
}

// A draft of a version reads as its number: designer/v10alpha1 is v10, so a new rule may leave when out, and designer/v8beta1 is v8, so it may not.
func TestRuleWrittenReadsADraftByItsNumber(t *testing.T) {
	for address, want := range map[string][]string{
		"designer/v9/definitions-file.schema.json":        {"description", "given", "then"},
		"designer/v10alpha1/definitions-file.schema.json": {"description", "given", "then"},
		"designer/v9beta2/definitions-file.schema.json":   {"description", "given", "then"},
		"designer/v8/definitions-file.schema.json":        ruleParts,
		"designer/v8beta1/definitions-file.schema.json":   ruleParts,
		"designer/v8gamma1/definitions-file.schema.json":  ruleParts,
	} {
		if got := ruleWritten(address); !slices.Equal(got, want) {
			t.Errorf("%s: ruleWritten is %v, want %v", address, got, want)
		}
	}
}
