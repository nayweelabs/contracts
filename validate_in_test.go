package contracts_test

import (
	"encoding/json"
	"errors"
	"maps"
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

func TestValidateInTakesAClosureWithAReleasedAddress(t *testing.T) {
	root, files, err := contracts.Closure("hubman/v2/catalog.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile("hubman/v2/samples/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(files)), func(key string) bool { return ownID(t, files[key]) != key }) {
		t.Fatal("the closure holds no alias, so this test covers none")
	}
	if err := contracts.ValidateIn(root, files, doc); err != nil {
		t.Fatal(err)
	}
}

func TestValidateInTakesAnAliasNextToItsOwnID(t *testing.T) {
	const root, alias, own = "https://example.com/test/palette.schema.json", "https://example.com/old/colour.schema.json", "https://example.com/test/colour.schema.json"
	files := map[string]json.RawMessage{
		root:  json.RawMessage(`{"$id": "` + root + `", "properties": {"colour": {"$ref": "` + alias + `"}}}`),
		alias: twoFiles[own],
		own:   twoFiles[own],
	}
	if err := contracts.ValidateIn(root, files, []byte(`{"colour":"teal"}`)); err != nil {
		t.Fatal(err)
	}
}

// ownID is the $id a schema file's text gives itself.
func ownID(t *testing.T, text json.RawMessage) string {
	t.Helper()
	var head struct {
		ID string `json:"$id"`
	}
	if err := json.Unmarshal(text, &head); err != nil {
		t.Fatal(err)
	}
	return head.ID
}

func TestValidateInReadsARefItIsNotGivenFromContracts(t *testing.T) {
	const root = "https://example.com/test/app-config.schema.json"
	files := map[string]json.RawMessage{root: json.RawMessage(`{"$id": "` + root + `", "$ref": "https://schemas.naywee.com/mankit/config/v1/config.schema.json"}`)}
	doc, err := os.ReadFile("testdata/bad/mankit/config/v1/config/a-typo-in-a-retention-key.json")
	if err != nil {
		t.Fatal(err)
	}
	var want, got *contracts.Invalid
	if !errors.As(contracts.Validate("mankit/config/v1/config.schema.json", doc), &want) {
		t.Fatal("Validate gave no *Invalid")
	}
	if !errors.As(contracts.ValidateIn(root, files, doc), &got) {
		t.Fatal("ValidateIn gave no *Invalid")
	}
	if !slices.Equal(got.Failures, want.Failures) {
		t.Errorf("got %+v, want %+v", got.Failures, want.Failures)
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

func TestValidateInRefusesABadSchemaABadKeyOrAMissingRoot(t *testing.T) {
	for name, c := range map[string]struct {
		root  string
		files map[string]json.RawMessage
	}{
		"not JSON":        {"https://example.com/test/broken.schema.json", map[string]json.RawMessage{"https://example.com/test/broken.schema.json": json.RawMessage(`{"type":`)}},
		"missing root":    {"https://example.com/test/nowhere.schema.json", twoFiles},
		"relative key":    {"settings.schema.json", map[string]json.RawMessage{"settings.schema.json": json.RawMessage(`{"type": "object"}`)}},
		"key not its $id": {"https://example.com/test/other.schema.json", map[string]json.RawMessage{"https://example.com/test/other.schema.json": twoFiles["https://example.com/test/settings.schema.json"]}},
	} {
		err := contracts.ValidateIn(c.root, c.files, []byte(`{}`))
		var invalid *contracts.Invalid
		if err == nil || errors.As(err, &invalid) || !strings.Contains(err.Error(), c.root) {
			t.Errorf("%s: got %v, want an error naming %s", name, err, c.root)
		}
	}
}
