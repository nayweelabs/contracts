package reader_test

import (
	"slices"
	"strings"
	"testing"

	"go.naywee.com/contracts/v2/reader"
)

// The rules an x-default may name; contracts#334's rule-name list (defaultRules) must say the same.
func TestRules(t *testing.T) {
	if got := reader.Rules(); !slices.Equal(got, []string{reader.LinkTypeByEnds}) {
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
