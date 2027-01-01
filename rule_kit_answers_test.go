package contracts_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"go.naywee.com/contracts/v2"
)

// failsAt is where a broken answer fails and the schema keyword that refuses it.
type failsAt struct{ location, keyword string }

// brokenRuleKitAnswers is the place each broken rule-kit rule-list, rule-show and rule-saved answer fails at, by version: the v1 answers carry a rule/v1, the v2 answers a rule/v2, so only v2 refuses a rule not upgraded.
var brokenRuleKitAnswers = map[string]map[string]failsAt{
	"v1": {
		"rule-list/data-as-array.json":          {"/data", "type"},
		"rule-list/matched-below-zero.json":     {"/data/summary/matched", "minimum"},
		"rule-list/other-contract.json":         {"/source/contract", "const"},
		"rule-list/row-without-file.json":       {"/data/rows/0", "required"},
		"rule-list/row-without-last-fired.json": {"/data/rows/1", "required"},
		"rule-list/row-without-runs.json":       {"/data/rows/1", "required"},
		"rule-list/rows-without-summary.json":   {"/data", "required"},
		"rule-list/rule-with-tags.json":         {"/data/rows/0/rule/metadata/tags", "additionalProperties"},
		"rule-show/file-on-the-machine.json":    {"/data/file", "not"},
		"rule-show/rule-without-then.json":      {"/data/rule/spec", "required"},
		"rule-show/without-text.json":           {"/data", "required"},
		"rule-saved/extra-field.json":           {"/data/created", "additionalProperties"},
	},
	"v2": {
		"rule-list/data-as-array.json":          {"/data", "type"},
		"rule-list/matched-below-zero.json":     {"/data/summary/matched", "minimum"},
		"rule-list/other-contract.json":         {"/source/contract", "const"},
		"rule-list/row-without-file.json":       {"/data/rows/0", "required"},
		"rule-list/row-without-last-fired.json": {"/data/rows/1", "required"},
		"rule-list/row-without-runs.json":       {"/data/rows/1", "required"},
		"rule-list/rows-without-summary.json":   {"/data", "required"},
		"rule-list/rule-not-upgraded.json":      {"/data/rows/0/rule/apiVersion", "const"},
		"rule-list/rule-with-tags.json":         {"/data/rows/0/rule/metadata/tags", "additionalProperties"},
		"rule-show/file-on-the-machine.json":    {"/data/file", "not"},
		"rule-show/rule-not-upgraded.json":      {"/data/rule/apiVersion", "const"},
		"rule-show/rule-without-then.json":      {"/data/rule/spec", "required"},
		"rule-show/without-text.json":           {"/data", "required"},
		"rule-saved/extra-field.json":           {"/data/created", "additionalProperties"},
		"rule-saved/rule-not-upgraded.json":     {"/data/rule/apiVersion", "const"},
	},
}

// Each broken rule-kit/v1 and rule-kit/v2 rule-list, rule-show and rule-saved answer fails once, at the place its name gives, and for nothing else: a case that also failed somewhere else would not prove its own reason. A new case there needs its place here.
func TestEachBrokenRuleKitAnswerFailsAtItsNamedPlace(t *testing.T) {
	for version, want := range brokenRuleKitAnswers {
		dir := filepath.Join("testdata", "bad", "rule-kit", version)
		seen := 0
		for _, kind := range []string{"rule-list", "rule-show", "rule-saved"} {
			files, err := filepath.Glob(filepath.Join(dir, kind, "*.json"))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range files {
				name := kind + "/" + filepath.Base(f)
				t.Run(version+"/"+name, func(t *testing.T) {
					w, ok := want[name]
					if !ok {
						t.Fatalf("a broken rule-kit/%s answer needs the place it fails at in this test", version)
					}
					seen++
					doc, err := os.ReadFile(f)
					if err != nil {
						t.Fatal(err)
					}
					err = contracts.Validate("rule-kit/"+version+"/"+kind+".schema.json", doc)
					var invalid *contracts.Invalid
					if !errors.As(err, &invalid) || len(invalid.Failures) != 1 {
						t.Fatalf("got %v, want one failure at %s", err, w.location)
					}
					if got := invalid.Failures[0]; got.Location != w.location || got.Keyword != w.keyword {
						t.Fatalf("failed at %s (%s), want %s (%s)", got.Location, got.Keyword, w.location, w.keyword)
					}
				})
			}
		}
		if seen != len(want) {
			t.Errorf("rule-kit/%s: found %d of the %d cases this test names", version, seen, len(want))
		}
	}
}
