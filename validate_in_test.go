package contracts_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.naywee.com/contracts/v2"
)

// twoFiles is an invented settings schema whose colour is in a second file, reached by $ref.
var twoFiles = map[string]json.RawMessage{
	"https://example.com/test/settings.schema.json": json.RawMessage(`{"$id": "https://example.com/test/settings.schema.json", "type": "object", "properties": {"colour": {"$ref": "colour.schema.json"}}, "additionalProperties": false}`),
	"https://example.com/test/colour.schema.json":   json.RawMessage(`{"$id": "https://example.com/test/colour.schema.json", "title": "Shade", "type": "string", "pattern": "^[a-z]+$"}`),
}

func TestValidateInTakesAGoodDocument(t *testing.T) {
	if err := contracts.ValidateIn("https://example.com/test/settings.schema.json", twoFiles, []byte(`{"colour":"teal"}`)); err != nil {
		t.Fatal(err)
	}
}

func TestValidateInGivesTheFailuresValidateGives(t *testing.T) {
	const schema = "designer/config/v1/config.schema.json"
	root, files, err := contracts.Closure(schema)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := filepath.Glob("testdata/bad/designer/config/v1/config/*.json")
	if err != nil || len(bad) == 0 {
		t.Fatalf("no bad files: %v", err)
	}
	for _, file := range bad {
		doc, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var want, got *contracts.Invalid
		if !errors.As(contracts.Validate(schema, doc), &want) {
			t.Fatalf("%s: Validate gave no *Invalid", file)
		}
		if !errors.As(contracts.ValidateIn(root, files, doc), &got) {
			t.Fatalf("%s: ValidateIn gave no *Invalid", file)
		}
		if !slices.Equal(got.Failures, want.Failures) {
			t.Errorf("%s: got %+v, want %+v", file, got.Failures, want.Failures)
		}
	}
}

func TestValidateInFollowsARefToAnotherGivenFile(t *testing.T) {
	err := contracts.ValidateIn("https://example.com/test/settings.schema.json", twoFiles, []byte(`{"colour":"Not Lowercase"}`))
	var invalid *contracts.Invalid
	if !errors.As(err, &invalid) || len(invalid.Failures) != 1 {
		t.Fatalf("got %v, want one failure", err)
	}
	if f := invalid.Failures[0]; f.Location != "/colour" || f.Keyword != "pattern" || !strings.Contains(f.Message, "shade") {
		t.Errorf("got %+v, want a pattern failure at /colour named by the second file's title", f)
	}
}

func TestValidateInRefusesABadSchemaOrAMissingRoot(t *testing.T) {
	for name, c := range map[string]struct {
		root  string
		files map[string]json.RawMessage
	}{
		"not JSON":     {"https://example.com/test/broken.schema.json", map[string]json.RawMessage{"https://example.com/test/broken.schema.json": json.RawMessage(`{"type":`)}},
		"missing root": {"https://example.com/test/nowhere.schema.json", twoFiles},
	} {
		err := contracts.ValidateIn(c.root, c.files, []byte(`{}`))
		var invalid *contracts.Invalid
		if err == nil || errors.As(err, &invalid) || !strings.Contains(err.Error(), c.root) {
			t.Errorf("%s: got %v, want an error naming %s", name, err, c.root)
		}
	}
}
