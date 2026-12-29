package contracts_test

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

// partOf is the part of doc a decoded JSON pointer names, or nil.
func partOf(doc any, pointer string) any {
	if pointer == "" {
		return doc
	}
	for _, token := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
		token = strings.NewReplacer("~1", "/", "~0", "~").Replace(token)
		switch n := doc.(type) {
		case map[string]any:
			doc = n[token]
		case []any:
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(n) {
				return nil
			}
			doc = n[i]
		default:
			return nil
		}
	}
	return doc
}

// TestClosureHoldsEveryRefOfEverySchema follows every $ref from each root the way a reader would, with only schemas in hand.
func TestClosureHoldsEveryRefOfEverySchema(t *testing.T) {
	files, err := filepath.Glob("*/*/*" + schemaSuffix)
	if err != nil || len(files) == 0 {
		t.Fatalf("no schemas: %v", err)
	}
	// an app's settings file has its folder one deeper, <app>/config/<version>/
	settings, err := filepath.Glob("*/config/*/*" + schemaSuffix)
	if err != nil || len(settings) == 0 {
		t.Fatalf("no config schemas: %v", err)
	}
	for _, file := range append(files, settings...) {
		root, schemas, err := contracts.Closure(file)
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		if want := schemaID(t, file); root != want {
			t.Errorf("%s: root %s, want %s", file, root, want)
		}
		type part struct{ address, pointer string }
		seen := map[part]bool{}
		todo := []part{{root, ""}}
		for len(todo) > 0 {
			at := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			if seen[at] {
				continue
			}
			seen[at] = true
			text, ok := schemas[at.address]
			if !ok {
				t.Errorf("%s: %s is not in schemas", file, at.address)
				continue
			}
			var doc map[string]any
			if err := json.Unmarshal(text, &doc); err != nil {
				t.Fatalf("%s: %s: %v", file, at.address, err)
			}
			id, _ := doc["$id"].(string)
			base, err := url.Parse(id)
			if err != nil {
				t.Fatalf("%s: %s: %v", file, at.address, err)
			}
			node := partOf(doc, at.pointer)
			if node == nil {
				t.Errorf("%s: nothing at %s#%s", file, at.address, at.pointer)
				continue
			}
			for _, ref := range refsIn(node, nil) {
				r, err := url.Parse(ref)
				if err != nil {
					t.Fatalf("%s: %s: %v", file, ref, err)
				}
				u := base.ResolveReference(r)
				next := part{pointer: u.Fragment}
				u.Fragment, u.RawFragment = "", ""
				next.address = u.String()
				todo = append(todo, next)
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

func TestClosureTakesAnEmptyFragmentAsTheWholeFile(t *testing.T) {
	root, _, err := contracts.Closure("designer/v3/defs.schema.json#")
	if err != nil {
		t.Fatal(err)
	}
	if want := schemaID(t, "designer/v3/defs.schema.json"); root != want {
		t.Fatalf("root %s, want %s", root, want)
	}
}

func TestClosureTakesAPercentEncodedPointer(t *testing.T) {
	root, _, err := contracts.Closure("designer/v3/defs.schema.json#/%24defs/document")
	if err != nil {
		t.Fatal(err)
	}
	if want := schemaID(t, "designer/v3/defs.schema.json") + "#/$defs/document"; root != want {
		t.Fatalf("root %s, want %s", root, want)
	}
}

// A compiler compiles the whole file a fragment is in, so a fragment's closure holds what the rest of its file reaches too.
func TestClosureOfAFragmentHoldsWhatItsWholeFileReaches(t *testing.T) {
	_, schemas, err := contracts.Closure("designer/v3/defs.schema.json#/$defs/document")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := schemas["https://schemas.naywee.com/problem/v2/problem.schema.json"]; !ok {
		t.Error("a schema only the rest of the root's file reaches is missing")
	}
	_, schemas, err = contracts.Closure("mankit/v5/notice.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := schemas["https://schemas.naywee.com/envelope/v3/envelope.schema.json"]; !ok {
		t.Error("a schema only the rest of a fragment $ref's file reaches is missing")
	}
	_, schemas, err = contracts.Closure("mankit/v3/license-list.schema.json#/$defs/data")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := schemas["https://github.com/ElderlyGate/contracts/mankit/v3/license-payload.schema.json"]; !ok {
		t.Error("a schema the part reaches through its own file is missing")
	}
}
