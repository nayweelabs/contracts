package reader_test

import (
	"slices"
	"strings"
	"testing"

	"go.naywee.com/contracts/v2/reader"
)

// The rules an x-default may name; contracts#334's rule-name list (defaultRules) must say the same.
func TestRules(t *testing.T) {
	want := []string{reader.AllWhenAbsent, reader.EarlierRuleValue, reader.LinkTypeByEnds, reader.NameFromID, reader.NameOfEntry, reader.ProductDerived, reader.SendMethodFromInitial}
	if got := reader.Rules(); !slices.Equal(got, want) {
		t.Errorf("rules %v", got)
	}
}

// A Link's type comes from its file first; with none it is about at a finding (D480), else it means what its label meant before types (card KBN-20261225-e185). Moved from designer#762 (definitions TestLinkTypeOf), with the same cases; Designer folds a label with its LabelKey, here lower case stands in for it.
func TestLinkTypeOf(t *testing.T) {
	annotates, traverses := map[string]bool{"related": true, "both": true}, map[string]bool{"calls": true, "both": true}
	for _, c := range []struct {
		name, written, label string
		finding              bool
		typ                  string
		about, flow, bad     bool
	}{
		{"about in the file wins over its label", reader.LinkAbout, "calls", false, reader.LinkAbout, true, false, false},
		{"flow in the file wins over its label", reader.LinkFlow, "related", false, reader.LinkFlow, false, true, false},
		{"an untyped label annotates names is about", "", "Related", false, "", true, false, false},
		{"an untyped label traverses names is flow", "", "CALLS", false, "", false, true, false},
		{"an untyped label in both lists is both, as before", "", "both", false, "", true, true, false},
		{"an untyped label in neither list is neither", "", "mentions", false, "", false, false, false},
		{"a bad type is read as untyped", "sideways", "related", false, "", true, false, true},
		{"a type is matched as written", "About", "mentions", false, "", false, false, true},
		{"an untyped link at a finding is about, whatever its label", "", "mentions", true, reader.LinkAbout, true, false, false},
		{"an untyped link at a finding keeps a traverses label's flow", "", "calls", true, reader.LinkAbout, true, true, false},
		{"flow in the file wins over the default at a finding", reader.LinkFlow, "related", true, reader.LinkFlow, false, true, false},
		{"a bad type at a finding is read as untyped, so about", "sideways", "mentions", true, reader.LinkAbout, true, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := reader.LinkTypeOf(c.written, strings.ToLower(c.label), c.finding, annotates, traverses)
			if got.Type != c.typ || got.About() != c.about || got.Flow() != c.flow || got.Bad != c.bad {
				t.Errorf("got %+v", got)
			}
		})
	}
}

// A finding at either end of a Link touches it.
func TestFindingsTouch(t *testing.T) {
	f := reader.Findings{"Risk": true}
	if !f.Touch("Risk", "Block") || !f.Touch("Block", "Risk") || f.Touch("Block", "Block") {
		t.Error("Touch reads a finding at neither end or misses one")
	}
}

// Each of Designer's rules fills its field from what its code reads (rules.go names the lines): a name from the id, a label from the key its thing is filed under, a rule's field from the rule it overrides, send's method from the request's initial one, and a value the product works out; all-when-absent and a rule with nothing to read from leave the field missing.
func TestFillByDesignersRules(t *testing.T) {
	s := testSchema(t, "rules", "https://example.test/reader/rules/rules.schema.json")
	earlier := map[string]map[string]any{"r1": {"description": "Risks are red."}}
	around := reader.Around{
		EarlierRule: func(id string) (map[string]any, bool) { r, ok := earlier[id]; return r, ok },
		Derived: func(pointer string) (any, bool) {
			if pointer == "/icon" {
				return "box", true
			}
			return nil, false
		},
	}
	for _, c := range []struct {
		name, thing, want string
		around            reader.Around
	}{
		{
			"every rule with something to read from",
			`{"metadata":{"id":"a1"},"features":{"edges":{}},"views":[{}],"rules":[{"id":"r1"}],"request":{"initial":{"method":"POST"},"send":{}}}`,
			`{"metadata":{"id":"a1","name":"a1"},"features":{"edges":{"label":"edges"}},"views":[{}],"rules":[{"id":"r1","description":"Risks are red."}],"request":{"initial":{"method":"POST"},"send":{"method":"POST"}},"icon":"box"}`,
			around,
		},
		{
			"nothing to read from leaves each field missing",
			`{"metadata":{},"rules":[{"id":"r2"}],"request":{"initial":{},"send":{}}}`,
			`{"metadata":{},"rules":[{"id":"r2"}],"request":{"initial":{},"send":{}}}`,
			reader.Around{},
		},
		{
			"a new rule, which overrides none, takes no earlier value",
			`{"rules":[{"id":"r2"}],"request":{"send":{}}}`,
			`{"rules":[{"id":"r2"}],"request":{"send":{}},"icon":"box"}`,
			around,
		},
		{
			"written fields are kept as written",
			`{"metadata":{"id":"a1","name":"one"},"features":{"edges":{"label":"Edges"}},"views":[{"label":"v","draws":["Block"]}],"rules":[{"id":"r1","description":"Mine."}],"request":{"initial":{"method":"POST"},"send":{"method":"PUT"}},"icon":"circle"}`,
			`{"metadata":{"id":"a1","name":"one"},"features":{"edges":{"label":"Edges"}},"views":[{"label":"v","draws":["Block"]}],"rules":[{"id":"r1","description":"Mine."}],"request":{"initial":{"method":"POST"},"send":{"method":"PUT"}},"icon":"circle"}`,
			around,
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
