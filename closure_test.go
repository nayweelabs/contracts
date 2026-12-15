package contracts_test

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"go.naywee.com/contracts/v2"
)

// refsIn appends every $ref value in node to found.
func refsIn(node any, found []string) []string {
	switch n := node.(type) {
	case map[string]any:
		for k, v := range n {
			if s, ok := v.(string); ok && k == "$ref" {
				found = append(found, s)
				continue
			}
			found = refsIn(v, found)
		}
	case []any:
		for _, v := range n {
			found = refsIn(v, found)
		}
	}
	return found
}

func TestClosureHoldsEveryRefOfEverySchema(t *testing.T) {
	files, err := filepath.Glob("*/*/*" + schemaSuffix)
	if err != nil || len(files) == 0 {
		t.Fatalf("no schemas: %v", err)
	}
	for _, file := range files {
		root, schemas, err := contracts.Closure(file)
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		if want := schemaID(t, file); root != want {
			t.Errorf("%s: root %s, want %s", file, root, want)
		}
		if _, ok := schemas[root]; !ok {
			t.Errorf("%s: the root is not in schemas", file)
		}
		for key, text := range schemas {
			var doc map[string]any
			if err := json.Unmarshal(text, &doc); err != nil {
				t.Fatalf("%s: %s: %v", file, key, err)
			}
			id, _ := doc["$id"].(string)
			base, err := url.Parse(id)
			if err != nil {
				t.Fatalf("%s: %s: %v", file, key, err)
			}
			for _, ref := range refsIn(doc, nil) {
				r, err := url.Parse(ref)
				if err != nil {
					t.Fatalf("%s: %s: %v", file, ref, err)
				}
				u := base.ResolveReference(r)
				u.Fragment, u.RawFragment = "", ""
				if _, ok := schemas[u.String()]; !ok {
					t.Errorf("%s: %s's $ref %s is not in schemas", file, id, ref)
				}
			}
		}
	}
}

func TestClosureGivesEachSchemaItsFileText(t *testing.T) {
	_, schemas, err := contracts.Closure("mankit/v4/config-file.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for file, id := range map[string]string{
		"mankit/v4/config-file.schema.json": "https://schemas.naywee.com/mankit/v4/config-file.schema.json",
		"envelope/v3/envelope.schema.json":  "https://schemas.naywee.com/envelope/v3/envelope.schema.json",
		"mankit/v3/config-file.schema.json": "https://github.com/ElderlyGate/contracts/mankit/v3/config-file.schema.json",
	} {
		want, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if string(schemas[id]) != string(want) {
			t.Errorf("%s: not the text of %s", id, file)
		}
	}
}

func TestClosureKeysASchemaByTheReleasedAddressThatNamesIt(t *testing.T) {
	_, schemas, err := contracts.Closure("designer/v1/agent-instructions-show.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	released := schemas["https://github.com/ElderlyGate/contracts/designer/v2/agent-instructions.schema.json"]
	own := schemas["https://schemas.naywee.com/designer/v2/agent-instructions.schema.json"]
	if len(released) == 0 || string(released) != string(own) {
		t.Fatal("the schema a released $ref names is not under both its addresses")
	}
}

func TestClosureRootKeepsTheFragment(t *testing.T) {
	root, schemas, err := contracts.Closure("designer/v3/defs.schema.json#/$defs/document")
	if err != nil {
		t.Fatal(err)
	}
	id := schemaID(t, "designer/v3/defs.schema.json")
	if root != id+"#/$defs/document" {
		t.Fatalf("root %s, want %s#/$defs/document", root, id)
	}
	if _, ok := schemas[id]; !ok {
		t.Fatal("the root's file is not in schemas")
	}
}

func TestClosureRefusesWhatIsNotThere(t *testing.T) {
	for _, p := range []string{
		"nothing/v1/nothing.schema.json",
		"designer/v3/defs.schema.json#/$defs/nothing",
		"designer/v3/defs.schema.json#$defs",
	} {
		if _, _, err := contracts.Closure(p); err == nil {
			t.Errorf("%s: taken, want a refusal", p)
		}
	}
}
