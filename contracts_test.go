package contracts_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.naywee.com/contracts/v2"
	"go.yaml.in/yaml/v3"
)

const schemaSuffix = ".schema.json"

// versionDirs lists every <dir>/<version>/ folder that holds schemas, an app's settings folder <app>/config/<version>/ among them.
func versionDirs(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*/*/*" + schemaSuffix)
	if err != nil {
		t.Fatal(err)
	}
	settings, _ := filepath.Glob("*/config/*/*" + schemaSuffix)
	files = append(files, settings...)
	seen := map[string]bool{}
	var dirs []string
	for _, f := range files {
		if dir := filepath.Dir(f); !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	if len(dirs) == 0 {
		t.Fatal("no contract folders found")
	}
	return dirs
}

func readJSON(t *testing.T, path string) any {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return doc
}

// compiler holds every schema in the repo, so one schema can refer to another.
func compiler(t *testing.T) *jsonschema.Compiler {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	c.UseLoader(contracts.Loader)
	for _, dir := range versionDirs(t) {
		schemas, _ := filepath.Glob(filepath.Join(dir, "*"+schemaSuffix))
		for _, path := range schemas {
			doc := readJSON(t, path)
			id, _ := doc.(map[string]any)["$id"].(string)
			if id == "" {
				t.Fatalf("%s: no $id", path)
			}
			if err := c.AddResource(id, doc); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		}
	}
	return c
}

func schemaID(t *testing.T, path string) string {
	t.Helper()
	id, _ := readJSON(t, path).(map[string]any)["$id"].(string)
	return id
}

func TestEverySchemaIsValidAgainstTheDraft(t *testing.T) {
	c := compiler(t)
	for _, dir := range versionDirs(t) {
		schemas, _ := filepath.Glob(filepath.Join(dir, "*"+schemaSuffix))
		for _, path := range schemas {
			t.Run(path, func(t *testing.T) {
				if _, err := c.Compile(schemaID(t, path)); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestEverySampleMeetsItsSchema(t *testing.T) {
	c := compiler(t)
	for _, dir := range versionDirs(t) {
		samples, _ := filepath.Glob(filepath.Join(dir, "samples", "*.json"))
		for _, path := range samples {
			t.Run(path, func(t *testing.T) {
				kind := strings.TrimSuffix(filepath.Base(path), ".json")
				schemaPath := filepath.Join(dir, kind+schemaSuffix)
				if _, err := os.Stat(schemaPath); err != nil {
					t.Fatalf("sample has no schema %s", schemaPath)
				}
				schema, err := c.Compile(schemaID(t, schemaPath))
				if err != nil {
					t.Fatal(err)
				}
				if err := schema.Validate(readJSON(t, path)); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// A product's built-in tables (builtins.json), which the reader's rules fill from, meet the builtins schema beside them.
func TestEveryBuiltinsMeetsItsSchema(t *testing.T) {
	c := compiler(t)
	tables, _ := filepath.Glob("*/*/builtins.json")
	if len(tables) == 0 {
		t.Fatal("no builtins.json found")
	}
	for _, path := range tables {
		t.Run(path, func(t *testing.T) {
			schema, err := c.Compile(schemaID(t, filepath.Join(filepath.Dir(path), "builtins"+schemaSuffix)))
			if err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(readJSON(t, path)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestEverySchemaHasASample(t *testing.T) {
	for _, dir := range versionDirs(t) {
		schemas, _ := filepath.Glob(filepath.Join(dir, "*"+schemaSuffix))
		for _, path := range schemas {
			kind := strings.TrimSuffix(filepath.Base(path), schemaSuffix)
			sample := filepath.Join(dir, "samples", kind+".json")
			if _, err := os.Stat(sample); err != nil {
				t.Errorf("%s has no sample %s", path, sample)
			}
		}
	}
}

func TestASampleThatBreaksItsSchemaIsCaught(t *testing.T) {
	c := compiler(t)
	schema, err := c.Compile(schemaID(t, "error/v1/error.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var bad map[string]any
	if err := json.Unmarshal([]byte(`{"code":"unsupported_contract","message":"no"}`), &bad); err != nil {
		t.Fatal(err)
	}
	if schema.Validate(bad) == nil {
		t.Fatal("unsupported_contract without supported versions must fail")
	}
}

type asyncMessage struct {
	Name    string `yaml:"name"`
	Payload struct {
		SchemaFormat string `yaml:"schemaFormat"`
		Schema       struct {
			Ref string `yaml:"$ref"`
		} `yaml:"schema"`
	} `yaml:"payload"`
}

type asyncAPI struct {
	AsyncAPI   string `yaml:"asyncapi"`
	Components struct {
		Messages map[string]asyncMessage `yaml:"messages"`
	} `yaml:"components"`
}

const draft2020Format = "application/schema+json;version=draft-2020-12"

// localRefs collects every "#/..." reference in a decoded YAML document.
func localRefs(node any, refs *[]string) {
	switch v := node.(type) {
	case map[string]any:
		for key, child := range v {
			if ref, ok := child.(string); ok && key == "$ref" && strings.HasPrefix(ref, "#/") {
				*refs = append(*refs, ref)
			}
			localRefs(child, refs)
		}
	case []any:
		for _, child := range v {
			localRefs(child, refs)
		}
	}
}

func resolves(doc any, ref string) bool {
	_, ok := lookup(doc, ref)
	return ok
}

// lookup gives the node a "#/..." reference names in doc, as JSON Pointer reads it (RFC 6901): ~1 is a slash and ~0 a tilde in a part, and a number is an index into a list.
func lookup(doc any, ref string) (any, bool) {
	node := doc
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		switch v := node.(type) {
		case map[string]any:
			child, ok := v[part]
			if !ok {
				return nil, false
			}
			node = child
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(v) || strconv.Itoa(i) != part {
				return nil, false
			}
			node = v[i]
		default:
			return nil, false
		}
	}
	return node, true
}

// fileRefs collects every $ref in a decoded YAML document that is not a plain "#/..." one: a reference into another file, or one that is malformed.
func fileRefs(node any, refs *[]string) {
	switch v := node.(type) {
	case map[string]any:
		for key, child := range v {
			if ref, ok := child.(string); ok && key == "$ref" && !strings.HasPrefix(ref, "#/") {
				*refs = append(*refs, ref)
			}
			fileRefs(child, refs)
		}
	case []any:
		for _, child := range v {
			fileRefs(child, refs)
		}
	}
}

// catalogRefProblems says what is wrong with the catalog doc in dir, inside the repo at root: a reference into another file must stay in the repo, links followed, and open that file, and a pointer, if it has one, must start with "#/" and name a node in it (no pointer names the whole file); each channel message, local or in another file, must land on a message with a name and a payload.
func catalogRefProblems(root, dir string, doc any) []string {
	seen := map[string]bool{}
	say := func(problem string) { seen[problem] = true }
	// follow gives the node ref names, or why it names none.
	follow := func(ref string) (any, string) {
		file, ptr, _ := strings.Cut(ref, "#")
		if ptr != "" && !strings.HasPrefix(ptr, "/") {
			return nil, ref + " has no #/ pointer"
		}
		if file == "" && ptr == "" {
			return nil, "an empty $ref does not resolve"
		}
		if file == "" {
			if node, ok := lookup(doc, "#"+ptr); ok {
				return node, ""
			}
			return nil, ref + " does not resolve"
		}
		if strings.Contains(file, ":") || filepath.IsAbs(file) {
			return nil, ref + " is not a path in the repo"
		}
		inside := func(root, file string) bool {
			rel, err := filepath.Rel(root, file)
			return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
		}
		absRoot, err1 := filepath.Abs(root)
		absFile, err2 := filepath.Abs(filepath.Join(dir, file))
		if err1 != nil || err2 != nil || !inside(absRoot, absFile) {
			return nil, ref + " leaves the repo"
		}
		// A link in the repo may lead out of it, so the check is made again on the real paths.
		realFile, err := filepath.EvalSymlinks(absFile)
		if err != nil {
			return nil, ref + " does not resolve"
		}
		realRoot, err := filepath.EvalSymlinks(absRoot)
		if err != nil || !inside(realRoot, realFile) {
			return nil, ref + " leaves the repo"
		}
		raw, err := os.ReadFile(realFile)
		if err != nil {
			return nil, ref + " does not resolve"
		}
		var other any
		if err := yaml.Unmarshal(raw, &other); err != nil {
			return nil, ref + " does not resolve"
		}
		if ptr == "" {
			return other, ""
		}
		if node, ok := lookup(other, "#"+ptr); ok {
			return node, ""
		}
		return nil, ref + " does not resolve"
	}
	var refs []string
	fileRefs(doc, &refs)
	for _, ref := range refs {
		if _, problem := follow(ref); problem != "" {
			say(problem)
		}
	}
	top, ok := doc.(map[string]any)
	if !ok {
		say("the catalog is not a map")
		return sortedKeys(seen)
	}
	channels, ok := top["channels"].(map[string]any)
	if !ok && top["channels"] != nil {
		say("channels is not a map")
	}
	for name, channel := range channels {
		ch, ok := channel.(map[string]any)
		if !ok {
			say("channel " + name + " is not a map")
			continue
		}
		messages, ok := ch["messages"].(map[string]any)
		if !ok && ch["messages"] != nil {
			say("channel " + name + " messages is not a map")
		}
		for key, entry := range messages {
			msg, ok := entry.(map[string]any)
			if !ok {
				say("channel " + name + " message " + key + " is not a map")
				continue
			}
			if ref, ok := msg["$ref"].(string); ok {
				target, problem := follow(ref)
				if problem != "" {
					say(problem)
					continue
				}
				msg, _ = target.(map[string]any)
			}
			if msg["name"] == nil || msg["payload"] == nil {
				say("channel " + name + " message " + key + " is not a message with a name and a payload")
			}
		}
	}
	return sortedKeys(seen)
}

func sortedKeys(set map[string]bool) []string {
	var keys []string
	for key := range set {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func TestEveryEventIsListedWithItsSchemaAndSample(t *testing.T) {
	c := compiler(t)
	// A new message in a folder's catalog is a minor, in place (CT-RULE-1); a folder may also add a catalog file that refers to another, as designer/v7 did.
	catalogs, _ := filepath.Glob("*/*/*.asyncapi.yaml")
	if len(catalogs) == 0 {
		t.Fatal("no events catalog found")
	}
	listed := map[string]bool{}
	channelsOf := map[string]map[string]channelEntry{}
	folders := map[string]bool{}
	// event/v2 only adds who caused an event, so every event/v1 event meets it too, and one check takes both envelopes.
	eventSchema, err := c.Compile(schemaID(t, "event/v2/event.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, catalog := range catalogs {
		raw, err := os.ReadFile(catalog)
		if err != nil {
			t.Fatal(err)
		}
		var api asyncAPI
		var doc any
		if err := yaml.Unmarshal(raw, &api); err != nil {
			t.Fatalf("%s: %v", catalog, err)
		}
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", catalog, err)
		}
		if api.AsyncAPI != "3.0.0" {
			t.Errorf("%s: asyncapi is %q, want 3.0.0", catalog, api.AsyncAPI)
		}
		var refs []string
		localRefs(doc, &refs)
		for _, ref := range refs {
			if !resolves(doc, ref) {
				t.Errorf("%s: %s does not resolve", catalog, ref)
			}
		}
		dir := filepath.Dir(catalog)
		folders[dir] = true
		for _, problem := range catalogRefProblems(".", dir, doc) {
			t.Errorf("%s: %s", catalog, problem)
		}
		channelsOf[catalog] = channelMessages(doc)
		for _, msg := range api.Components.Messages {
			listed[filepath.Join(dir, msg.Payload.Schema.Ref)] = true
			t.Run(msg.Name, func(t *testing.T) {
				if msg.Payload.SchemaFormat != draft2020Format {
					t.Fatalf("schemaFormat is %q, want %q", msg.Payload.SchemaFormat, draft2020Format)
				}
				schemaPath := filepath.Join(dir, msg.Payload.Schema.Ref)
				if filepath.Base(schemaPath) != msg.Name+schemaSuffix {
					t.Fatalf("payload schema of %s is %s", msg.Name, schemaPath)
				}
				sample := readJSON(t, filepath.Join(dir, "samples", msg.Name+".json"))
				if err := eventSchema.Validate(sample); err != nil {
					t.Fatalf("not an event: %v", err)
				}
				payload, err := c.Compile(schemaID(t, schemaPath))
				if err != nil {
					t.Fatal(err)
				}
				if err := payload.Validate(sample); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
	for _, dir := range sortedKeys(folders) {
		schemas, _ := filepath.Glob(filepath.Join(dir, "*"+schemaSuffix))
		for _, path := range schemas {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			isEvent := strings.Contains(string(raw), "event/v1/event.schema.json") || strings.Contains(string(raw), "event/v2/event.schema.json") || strings.Contains(string(raw), "event/v3/event.schema.json")
			if isEvent && !listed[path] {
				t.Errorf("%s is an event schema that no catalog in %s lists", path, dir)
			}
		}
	}
	// A catalog built on another catalog of its folder sends every message that one does, each by $ref to the same message, so a reader needs only the newest.
	for _, catalog := range catalogs {
		for _, other := range catalogs {
			if other == catalog || filepath.Dir(other) != filepath.Dir(catalog) || !refersTo(catalog, filepath.Base(other)) {
				continue
			}
			for _, key := range sortedEntryKeys(channelsOf[other]) {
				entry, ok := channelsOf[catalog][key]
				if !ok {
					t.Errorf("%s is built on %s but its channels leave out %s", catalog, other, key)
					continue
				}
				if got, want := refTarget(catalog, key, entry), refTarget(other, key, channelsOf[other][key]); got != want {
					t.Errorf("%s is built on %s but its channel message %s is %s, not %s", catalog, other, key, got, want)
				}
			}
		}
	}
}

// channelEntry is where a catalog's channel message sits, and the $ref it holds, if any.
type channelEntry struct {
	channel, ref string
}

// channelMessages is every message on every channel of a decoded catalog, by its key.
func channelMessages(doc any) map[string]channelEntry {
	entries := map[string]channelEntry{}
	top, _ := doc.(map[string]any)
	channels, _ := top["channels"].(map[string]any)
	for name, channel := range channels {
		ch, _ := channel.(map[string]any)
		messages, _ := ch["messages"].(map[string]any)
		for key, message := range messages {
			m, _ := message.(map[string]any)
			ref, _ := m["$ref"].(string)
			entries[key] = channelEntry{channel: name, ref: ref}
		}
	}
	return entries
}

// refTarget is the message a channel entry of the catalog file is: the file and pointer its $ref names, the file's own pointer when it holds the message itself.
func refTarget(catalog, key string, entry channelEntry) string {
	if entry.ref == "" {
		return filepath.Clean(catalog) + "#/channels/" + entry.channel + "/messages/" + key
	}
	file, ptr, _ := strings.Cut(entry.ref, "#")
	if file == "" {
		return filepath.Clean(catalog) + "#" + ptr
	}
	return filepath.Join(filepath.Dir(catalog), file) + "#" + ptr
}

func sortedEntryKeys(entries map[string]channelEntry) []string {
	var keys []string
	for key := range entries {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// refersTo says the catalog file has a $ref into the file named other, beside it.
func refersTo(catalog, other string) bool {
	raw, err := os.ReadFile(catalog)
	if err != nil {
		return false
	}
	var doc any
	if yaml.Unmarshal(raw, &doc) != nil {
		return false
	}
	var refs []string
	fileRefs(doc, &refs)
	for _, ref := range refs {
		if file, _, _ := strings.Cut(ref, "#"); file == other || file == "./"+other {
			return true
		}
	}
	return false
}

func TestACatalogRefIntoAnotherFileIsFollowed(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "app/v1/events.asyncapi.yaml"), `components:
  messages:
    seen:
      name: app.thing.seen
      payload: {}
    bare:
      contentType: application/json
    a/b~c:
      name: app.odd.seen
      payload: {}
  list:
    - name: app.listed.seen
      payload: {}
`)
	// A catalog outside the repo that would pass if it were followed.
	write(filepath.Join(base, "outside/events.asyncapi.yaml"), `components:
  messages:
    seen:
      name: app.thing.seen
      payload: {}
`)
	// A link inside the repo to the catalog outside it.
	if err := os.Symlink(filepath.Join(base, "outside"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	one := func(ref string) string {
		return "channels:\n  events:\n    messages:\n      m:\n        $ref: '" + ref + "'\n"
	}
	cases := []struct {
		name, catalog string
		want          []string
	}{
		{"a message in another file", one("../v1/events.asyncapi.yaml#/components/messages/seen"), nil},
		{"a pointer with ~1 and ~0", one("../v1/events.asyncapi.yaml#/components/messages/a~1b~0c"), nil},
		{"a pointer with an array index", one("../v1/events.asyncapi.yaml#/components/list/0"), nil},
		{"a typo", one("../v1/events.asyncapi.yaml#/components/messages/sen"), []string{"../v1/events.asyncapi.yaml#/components/messages/sen does not resolve"}},
		{"a file that is not there", one("../v0/events.asyncapi.yaml#/components/messages/seen"), []string{"../v0/events.asyncapi.yaml#/components/messages/seen does not resolve"}},
		{"a target with no name", one("../v1/events.asyncapi.yaml#/components/messages/bare"), []string{"channel events message m is not a message with a name and a payload"}},
		{"no pointer, so the whole catalog", one("../v1/events.asyncapi.yaml"), []string{"channel events message m is not a message with a name and a payload"}},
		{"no pointer into a file that is not there", one("../v0/events.asyncapi.yaml"), []string{"../v0/events.asyncapi.yaml does not resolve"}},
		{"a pointer with no slash", one("../v1/events.asyncapi.yaml#components/messages/seen"), []string{"../v1/events.asyncapi.yaml#components/messages/seen has no #/ pointer"}},
		{"a local pointer with no slash", one("#components/messages/seen"), []string{"#components/messages/seen has no #/ pointer"}},
		{"a URL", one("https://example.com/events.asyncapi.yaml#/components/messages/seen"), []string{"https://example.com/events.asyncapi.yaml#/components/messages/seen is not a path in the repo"}},
		{"a path that leaves the repo", one("../../../outside/events.asyncapi.yaml#/components/messages/seen"), []string{"../../../outside/events.asyncapi.yaml#/components/messages/seen leaves the repo"}},
		{"a link in the repo to a file outside it", one("../../link/events.asyncapi.yaml#/components/messages/seen"), []string{"../../link/events.asyncapi.yaml#/components/messages/seen leaves the repo"}},
		{"a catalog that is a list", "- 1\n", []string{"the catalog is not a map"}},
		{"channels that are a list", "channels: [1]\n", []string{"channels is not a map"}},
		{"a channel that is a number", "channels:\n  events: 3\n", []string{"channel events is not a map"}},
		{"messages that are a list", "channels:\n  events:\n    messages: [1]\n", []string{"channel events messages is not a map"}},
		{"a message that is a number", "channels:\n  events:\n    messages:\n      m: 3\n", []string{"channel events message m is not a map"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var doc any
			if err := yaml.Unmarshal([]byte(c.catalog), &doc); err != nil {
				t.Fatal(err)
			}
			got := catalogRefProblems(root, filepath.Join(root, "app/v2"), doc)
			if !slices.Equal(got, c.want) {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestNoSamplesWithoutSchemas(t *testing.T) {
	known := map[string]bool{}
	for _, dir := range versionDirs(t) {
		known[dir] = true
	}
	samples, _ := filepath.Glob("*/*/samples/*.json")
	settings, _ := filepath.Glob("*/config/*/samples/*.json")
	for _, path := range append(samples, settings...) {
		if dir := filepath.Dir(filepath.Dir(path)); !known[dir] {
			t.Errorf("%s is in a folder with no schemas", path)
		}
	}
}

// Each file in testdata/good/<dir>/<version>/<kind>/ must meet <dir>/<version>/<kind>.schema.json: the shapes a schema takes beyond its one sample. A .yaml file is a file a person writes, read as YAML first.
func TestMoreSamplesAreTaken(t *testing.T) {
	c := compiler(t)
	cases, err := sampleCases("good")
	if err != nil || len(cases) == 0 {
		t.Fatalf("no more samples found: %v", err)
	}
	for _, path := range cases {
		t.Run(path, func(t *testing.T) {
			kindDir := filepath.Dir(path)
			schemaPath := filepath.Join(strings.TrimPrefix(filepath.Dir(kindDir), "testdata/good/"), filepath.Base(kindDir)+schemaSuffix)
			schema, err := c.Compile(schemaID(t, schemaPath))
			if err != nil {
				t.Fatal(err)
			}
			doc, err := readSample(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(doc); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// parseErrors is, for each parse- sample, a part of the error YAML must give for it, so the case fails for the reason its name says and not for a typo elsewhere in the file.
var parseErrors = map[string]string{
	"parse-duplicate-key.yaml":                  "already defined",
	"parse-function-first.yaml":                 "did not find expected comment or line break",
	"parse-two-keys-on-one-line.yaml":           "mapping values are not allowed",
	"parse-unquoted-filter-path-in-braces.yaml": "found character that cannot start any token",
	"parse-unquoted-question-badge.yaml":        "mapping keys are not allowed in this context",
	"parse-unquoted-star.yaml":                  "did not find expected alphabetic or numeric character",
}

// Each file in testdata/bad/<dir>/<version>/<kind>/ must fail <dir>/<version>/<kind>.schema.json; one whose name starts with parse- is instead a .yaml file YAML cannot read, which a reader refuses as a whole before any schema, with the error parseErrors names for it.
func TestBrokenSamplesAreRefused(t *testing.T) {
	c := compiler(t)
	cases, _ := sampleCases("bad")
	if len(cases) == 0 {
		t.Fatal("no broken samples found")
	}
	for _, path := range cases {
		t.Run(path, func(t *testing.T) {
			kindDir := filepath.Dir(path)
			schemaPath := filepath.Join(strings.TrimPrefix(filepath.Dir(kindDir), "testdata/bad/"), filepath.Base(kindDir)+schemaSuffix)
			schema, err := c.Compile(schemaID(t, schemaPath))
			if err != nil {
				t.Fatal(err)
			}
			doc, err := readSample(path)
			unreadable := strings.HasPrefix(filepath.Base(path), "parse-")
			switch {
			case unreadable && err == nil:
				t.Fatal("a parse- sample is one YAML cannot read, and this one was read")
			case unreadable:
				want, ok := parseErrors[filepath.Base(path)]
				if !ok {
					t.Fatal("a parse- sample needs the error it expects in parseErrors")
				}
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("YAML refused it with %q, not with %q", err, want)
				}
				return
			case err != nil:
				t.Fatal(err)
			}
			if schema.Validate(doc) == nil {
				t.Fatal("a broken sample was accepted")
			}
		})
	}
}

// A product fills rule-kit/v3's product slot (D638) with the shape of its own actions: testdata/rule-kit/v3/product-actions/ holds a test-only product, shop, whose rule schema gives that shape; each file in good/ meets it and each in bad/ fails it. Rules with no product key read the same through shop's schema as through rule-kit/v3's own: every rule-kit/v3 rule in testdata/good, JSON or YAML, and rule-kit/v3's own sample rule.json pass it, and every one in testdata/bad YAML can read still fails it, but product-action-without-a-product.yaml, which rule-kit/v3 alone refuses as no product gives a shape there, and which shop's shape takes.
func TestRuleV3TakesAProductsOwnActions(t *testing.T) {
	dir := filepath.Join("testdata", "rule-kit", "v3", "product-actions")
	c := compiler(t)
	shop := readJSON(t, filepath.Join(dir, "shop-rule.schema.json"))
	id, _ := shop.(map[string]any)["$id"].(string)
	if err := c.AddResource(id, shop); err != nil {
		t.Fatal(err)
	}
	schema, err := c.Compile(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, class := range []string{"good", "bad"} {
		var own, rules []string
		for _, ext := range []string{"*.json", "*.yaml"} {
			found, _ := filepath.Glob(filepath.Join(dir, class, ext))
			own = append(own, found...)
			found, _ = filepath.Glob(filepath.Join("testdata", class, "rule-kit", "v3", "rule", ext))
			rules = append(rules, found...)
		}
		if class == "good" {
			rules = append(rules, filepath.Join("rule-kit", "v3", "samples", "rule.json"))
		}
		if len(own) == 0 || len(rules) == 0 {
			t.Fatalf("no %s samples in %s or for rule-kit/v3's rule", class, dir)
		}
		for _, path := range append(own, rules...) {
			if base := filepath.Base(path); strings.HasPrefix(base, "parse-") || base == "product-action-without-a-product.yaml" {
				continue
			}
			t.Run(path, func(t *testing.T) {
				doc, err := readSample(path)
				if err != nil {
					t.Fatal(err)
				}
				err = schema.Validate(doc)
				switch {
				case class == "good" && err != nil:
					t.Fatal(err)
				case class == "bad" && err == nil:
					t.Fatal("shop's rule schema took a broken rule")
				}
			})
		}
	}
}

// ruleV3PathCodes is, for each rule-kit/v3 bad sample of a path or a function (D650), its error code, the part of the file that is wrong, and what to write instead. unknown_function, function_prefix and bare_compare are the design's 5.6 table's; count_step and kind_filter were settled in step 1.1c, as the table names no code for them.
var ruleV3PathCodes = map[string]struct{ code, wrong, fix string }{
	"function-unknown.yaml":             {"unknown_function", "nwfn.sum", "nwfn.count"},
	"function-without-prefix-pipe.yaml": {"function_prefix", "| count", "| nwfn.count"},
	"function-without-prefix-call.yaml": {"function_prefix", "count(links", "nwfn.count(links"},
	"count-step.yaml":                   {"count_step", "links.about.Blocker.count", "links.about.Blocker | nwfn.count"},
	"count-step-in-text.yaml":           {"count_step", "{links.about.Risk.count}", "{links.about.Risk | nwfn.count}"},
	"kind-filter.yaml":                  {"kind_filter", "links.about[kind=Risk]", "links.about.Risk"},
	"function-name-as-path.yaml":        {"unknown_function", "nwfn.sum", "nwfn.count(links.about.Risk)"},
	"function-unknown-in-badge.yaml":    {"unknown_function", "nwfn.sum", "nwfn.count"},
	"kind-filter-path.yaml":             {"kind_filter", "links.about[kind=Risk]", "links.about.Risk"},
	"bare-compare.yaml":                 {"bare_compare", "{ over: 0, from: 1 }", "{ from: 1, to: { over: 0 } }"},
}

// Each sample in ruleV3PathCodes is refused by rule-kit/v3's rule schema and taken once its wrong part is written as the fix says, so it is refused for the reason its code names and not for a typo elsewhere; and rule-kit/v3/defs.schema.json names the code where it says what is refused.
func TestEveryRuleV3PathCodeHasARefusedSample(t *testing.T) {
	c := compiler(t)
	schema, err := c.Compile(schemaID(t, filepath.Join("rule-kit", "v3", "rule"+schemaSuffix)))
	if err != nil {
		t.Fatal(err)
	}
	defs, err := os.ReadFile(filepath.Join("rule-kit", "v3", "defs"+schemaSuffix))
	if err != nil {
		t.Fatal(err)
	}
	for name, code := range ruleV3PathCodes {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(string(defs), "error code "+code.code) {
				t.Errorf("defs.schema.json does not name the error code %s", code.code)
			}
			raw, err := os.ReadFile(filepath.Join("testdata", "bad", "rule-kit", "v3", "rule", name))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), code.wrong) {
				t.Fatalf("the sample does not hold %q", code.wrong)
			}
			for _, f := range []struct {
				raw  []byte
				take bool
			}{{raw, false}, {[]byte(strings.ReplaceAll(string(raw), code.wrong, code.fix)), true}} {
				doc, err := parseSample(f.raw, true)
				if err != nil {
					t.Fatal(err)
				}
				switch err := schema.Validate(doc); {
				case f.take && err != nil:
					t.Fatalf("with %q written as %q it is still refused: %v", code.wrong, code.fix, err)
				case !f.take && err == nil:
					t.Fatal("a broken sample was accepted")
				}
			}
		})
	}
}

// Every rule-kit/v3 good sample of a function in the pipe form, function-<case>-pipe.yaml, has its partner in the call form, function-<case>-call.yaml, and the two say the same rule (D650): with each path | nwfn.<name> written as nwfn.<name>(path), the pipe file reads as the same document as its partner.
func TestFunctionFormsReadTheSame(t *testing.T) {
	dir := filepath.Join("testdata", "good", "rule-kit", "v3", "rule")
	pipe := regexp.MustCompile(`([A-Za-z_][^\s{}|"(),]*) *\| *(nwfn\.[a-z]+)`)
	pipes, _ := filepath.Glob(filepath.Join(dir, "function-*-pipe.yaml"))
	calls, _ := filepath.Glob(filepath.Join(dir, "function-*-call.yaml"))
	if len(pipes) == 0 || len(pipes) != len(calls) {
		t.Fatalf("%d pipe samples and %d call samples; each pipe needs its call partner", len(pipes), len(calls))
	}
	for _, path := range pipes {
		t.Run(path, func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !pipe.Match(raw) {
				t.Fatal("a pipe sample holds no pipe")
			}
			got, err := parseSample(pipe.ReplaceAll(raw, []byte("$2($1)")), true)
			if err != nil {
				t.Fatal(err)
			}
			want, err := readSample(strings.TrimSuffix(path, "-pipe.yaml") + "-call.yaml")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("the pipe form reads as %v, its call partner as %v", got, want)
			}
		})
	}
}

// rule-kit/v3's path grammar (design 5.1, D650) is written as a regular expression in four places of defs.schema.json: path, functionPath, arrow and template. A pattern cannot point to another, so each holds its own copy of the step and the filter. ruleV3Patterns builds all four from one set of pieces, and the schema's text must be exactly what it builds, so a change to a step, a filter or a function is made once here and the copies never drift.
func TestRuleV3PathPatternsAreBuiltFromOnePiece(t *testing.T) {
	var defs struct {
		Defs map[string]struct {
			Pattern string `json:"pattern"`
		} `json:"$defs"`
	}
	raw, err := os.ReadFile(filepath.Join("rule-kit", "v3", "defs"+schemaSuffix))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &defs); err != nil {
		t.Fatal(err)
	}
	for name, want := range ruleV3Patterns() {
		if got := defs.Defs[name].Pattern; got != want {
			t.Errorf("$defs/%s pattern is not the one built from the pieces:\n got %s\nwant %s", name, got, want)
		}
	}
}

// ruleV3Patterns is the four patterns of rule-kit/v3's path grammar, built from one set of pieces. A step is any word but count and nwfn: how many is a function, and nwfn. starts every function. A step's filter key is any word but kind, as the kind is a step; after spec. or data. every part is a key, so there the filter key may be kind. In a template a filter value takes no brace, so a stray brace is still caught.
func ruleV3Patterns() map[string]string {
	const (
		first     = "A-Za-z_"
		rest      = "A-Za-z0-9_-"
		key       = "[" + first + "][" + rest + "]*"
		function  = `nwfn\.count`
		value     = `("[^"]*"|!?[^\s\[\],"]+)`
		values    = `(` + value + `|\[` + value + `(, ?` + value + `)*\])`
		arrowTail = `( ` + values + `)? ->( ` + values + `)?$`
	)
	step := anyWordBut(first, rest, "count", "nwfn")
	filter := func(filterKey, noValue string) string {
		test := filterKey + `!?=("[^"]*"|[^,\]"` + noValue + `]+)`
		return `(\[` + test + `(,` + test + `)*\])?`
	}
	body := func(stepFilter, keyFilter string) string {
		return "(" + step + stepFilter + `(\.` + step + stepFilter + `)*(\.(spec|data)(\.` + key + keyFilter + `)*)?|(spec|data)(\.` + key + keyFilter + `)*)`
	}
	withFilters := func(noValue string) string {
		return body(filter(anyWordBut("a-z", rest, "kind"), noValue), filter("[a-z]["+rest+"]*", noValue))
	}
	onPath := func(noValue string) string {
		path := withFilters(noValue)
		return "(" + path + ` *\| *` + function + "|" + function + `\(` + path + `\))`
	}
	return map[string]string{
		"path":         "^!?" + withFilters("") + "$",
		"functionPath": "^" + onPath("") + "$",
		"arrow":        "^" + withFilters("") + arrowTail,
		"template":     `^([^{}]|\{\{|\}\}|\{(` + body("", "") + "|" + onPath("{}") + `)\})*$`,
	}
}

// anyWordBut is a pattern for one word whose first character is in the class first and every other in rest, but none of words; RE2 has no look-ahead, so each left-out word is spelled out a character at a time. Each word is lower case, and no two have the same length.
func anyWordBut(first, rest string, words ...string) string {
	byLength := map[int]string{}
	longest := 0
	for _, w := range words {
		byLength[len(w)] = w
		longest = max(longest, len(w))
	}
	var parts []string
	free := 0
	for n := 1; n <= longest; n++ {
		w, left := byLength[n]
		if !left {
			free++
			continue
		}
		if free > 0 {
			parts = append(parts, "["+first+"]"+times(rest, n-free-1, n-2))
			free = 0
		}
		for i := range n {
			class := rest
			if i == 0 {
				class = first
			}
			parts = append(parts, w[:i]+"["+withoutLetter(class, w[i])+"]"+times(rest, n-i-1, n-i-1))
		}
	}
	parts = append(parts, "["+first+"]["+rest+"]{"+strconv.Itoa(longest)+",}")
	return "(" + strings.Join(parts, "|") + ")"
}

// times is the character class class, from lo to hi times, as a pattern; nothing when hi is 0.
func times(class string, lo, hi int) string {
	switch {
	case hi == 0:
		return ""
	case lo == 1 && hi == 1:
		return "[" + class + "]"
	case lo == hi:
		return "[" + class + "]{" + strconv.Itoa(lo) + "}"
	}
	return "[" + class + "]{" + strconv.Itoa(lo) + "," + strconv.Itoa(hi) + "}"
}

// withoutLetter is the character class class with the lower-case letter c taken out of its a-z.
func withoutLetter(class string, c byte) string {
	part := func(lo, hi byte) string {
		switch {
		case lo > hi:
			return ""
		case lo == hi:
			return string(lo)
		case lo+1 == hi:
			return string([]byte{lo, hi})
		}
		return string(lo) + "-" + string(hi)
	}
	return strings.Replace(class, "a-z", part('a', c-1)+part(c+1, 'z'), 1)
}

// sampleCases is every .json and .yaml file in testdata/<class>/<dir>/<version>/<kind>/, and in testdata/<class>/<app>/config/<version>/<kind>/ for an app's settings folder.
func sampleCases(class string) ([]string, error) {
	var cases []string
	for _, ext := range []string{".json", ".yaml"} {
		found, err := filepath.Glob(filepath.Join("testdata", class, "*", "*", "*", "*"+ext))
		if err != nil {
			return nil, err
		}
		settings, err := filepath.Glob(filepath.Join("testdata", class, "*", "config", "*", "*", "*"+ext))
		if err != nil {
			return nil, err
		}
		cases = append(cases, found...)
		cases = append(cases, settings...)
	}
	return cases, nil
}

// readSample reads one sample file; a .yaml file is read as YAML, with every key in a map once, and handed on as the JSON it is.
func readSample(path string) (any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseSample(raw, filepath.Ext(path) == ".yaml")
}

// parseSample reads a sample's bytes as readSample does, as YAML when asYAML is set.
func parseSample(raw []byte, asYAML bool) (any, error) {
	var err error
	if asYAML {
		var doc any
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		if raw, err = json.Marshal(doc); err != nil {
			return nil, err
		}
	}
	return jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
}

// apiversion/v2/forms.yaml is the live table; apiversion/v1/forms.yaml is kept frozen as released, and both meet their own schema.
func TestApiVersionFormsListEveryFormOnce(t *testing.T) {
	for _, v := range []string{"v1", "v2"} {
		t.Run(v, func(t *testing.T) { formsListEveryFormOnce(t, v) })
	}
}

func formsListEveryFormOnce(t *testing.T, v string) {
	c := compiler(t)
	schema, err := c.Compile(schemaID(t, "apiversion/"+v+"/forms.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Forms []struct {
			New     string   `yaml:"new"`
			Old     []string `yaml:"old"`
			App     string   `yaml:"app"`
			Kinds   []string `yaml:"kinds"`
			Upgrade string   `yaml:"upgrade"`
		} `yaml:"forms"`
	}
	raw, err := os.ReadFile("apiversion/" + v + "/forms.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(doc); err != nil {
		t.Fatal(err)
	}
	envelope := readJSON(t, "envelope/v1/envelope.schema.json").(map[string]any)
	pattern := envelope["properties"].(map[string]any)["apiVersion"].(map[string]any)["pattern"].(string)
	newForm := regexp.MustCompile(pattern)
	current := map[string]bool{}
	oldIn := map[string]string{}
	for _, row := range table.Forms {
		if !newForm.MatchString(row.New) {
			t.Errorf("new form %q is not an envelope apiVersion", row.New)
		}
		if current[row.New] {
			t.Errorf("form %s is listed twice", row.New)
		}
		current[row.New] = true
		// The frozen v1 table keeps the design form it was released with.
		if v == "v2" && slices.Contains(row.Kinds, "*") && row.New != "naywee/designer/design/v5" && row.New != "naywee/designer/design/v6" && row.New != "naywee/designer/design/v7" {
			t.Errorf("%s: only a design's kinds are open, \"*\" belongs to naywee/designer/design/v5, v6 and v7", row.New)
		}
		if len(row.Old) == 0 {
			continue
		}
		// The frozen v1 table names hubman's command as it was released; v2 names the row's app's own command, or leaves upgrade out.
		if want := "hubman product migrate " + row.App + " <folder>"; v == "v1" && row.Upgrade != want {
			t.Errorf("%s: upgrade is %q, want %q", row.New, row.Upgrade, want)
		}
		if want := "nw-" + row.App + " "; v == "v2" && row.Upgrade != "" && !strings.HasPrefix(row.Upgrade, want) {
			t.Errorf("%s: upgrade is %q, not a command of %s", row.New, row.Upgrade, row.App)
		}
		for _, old := range row.Old {
			if other, seen := oldIn[old]; seen {
				t.Errorf("%s is an old form of both %s and %s", old, other, row.New)
			}
			oldIn[old] = row.New
		}
	}
}
