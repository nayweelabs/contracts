package contracts_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.naywee.com/contracts/v2"
)

// defaultsOn is each new version the default marker checks hold for (CT-RULE-7, G-CODE-9), the one place they are turned on: its folder, such as designer/v8, and the key in steps of its upgrade step from the version before, "" for a product's first version. A version is listed once it is in, so contracts' CI stays green until then.
var defaultsOn = []struct{ version, step string }{
	{"rule-kit/v3", ""},
}

// Each listed version's own schema files keep CT-RULE-7, and its upgrade step keeps what the old version read (CT-RULE-3): each testdata/defaults/steps/<step>/<case>.shortest.json, an old file with only what it needs, beside <case>.read.json, that file with every old default written out.
func TestDefaultMarkersInNewVersions(t *testing.T) {
	for _, on := range defaultsOn {
		t.Run(on.version, func(t *testing.T) {
			files, _ := filepath.Glob(filepath.Join(on.version, "*"+schemaSuffix))
			if len(files) == 0 {
				t.Fatalf("no schemas in %s", on.version)
			}
			var ids []string
			for _, f := range files {
				ids = append(ids, schemaID(t, f))
			}
			problems, err := markerProblems(contracts.Loader, ids)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range problems {
				t.Error(p)
			}
			if on.step == "" {
				return
			}
			s, ok := steps[on.step]
			if !ok {
				t.Fatalf("no upgrade step %s", on.step)
			}
			shortest, _ := filepath.Glob(filepath.Join("testdata", "defaults", "steps", on.step, "*.shortest.json"))
			if len(shortest) == 0 {
				t.Fatalf("the step %s has no shortest old file in testdata/defaults/steps", on.step)
			}
			for _, p := range shortest {
				old := readFile(t, p)
				read := readFile(t, strings.TrimSuffix(p, ".shortest.json")+".read.json")
				if err := stepKeepsDefaults(contracts.Loader, s.step, schemaID(t, s.to(kindOf(t, old))), old, read); err != nil {
					t.Errorf("%s: %v", p, err)
				}
			}
		})
	}
}

// markerKeys are CT-RULE-7's three markers, each saying what a reader uses for a missing optional field.
var markerKeys = []string{"default", "x-missing", "x-default"}

// The keywords the walk follows, by what their schemas hold for: every allOf schema and $ref target holds with the schema it is in; a oneOf, anyOf, then or else schema, or a dependentSchemas entry, holds only sometimes and may add fields of its own; the rest hold for the values inside it. if and not are left out, as they test fields and never declare one.
var (
	branchLists = []string{"oneOf", "anyOf"}
	branchOnes  = []string{"then", "else"}
	belowOnes   = []string{"items", "additionalProperties", "unevaluatedProperties", "unevaluatedItems"}
)

// place is one schema: the address of its file and the JSON pointer to it there.
type place struct{ file, pointer string }

func (p place) String() string { return p.file + "#" + p.pointer }

func (p place) at(tokens ...string) place {
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	for _, t := range tokens {
		p.pointer += "/" + escape.Replace(t)
	}
	return p
}

// schema is a schema object at its place, and whether it is one of the checked version's own files.
type schema struct {
	place
	node map[string]any
	own  bool
}

// markerCheck holds one version's own schema files to CT-RULE-7; a $ref into another folder is read for what it requires and declares, never checked, as those shapes are checked once their own new version is listed.
type markerCheck struct {
	loader   jsonschema.URLLoader
	folder   string
	compiler *jsonschema.Compiler
	walked   map[string]bool
	found    []string
}

// markerProblems is every place the schema files at files, each by its $id and all in one folder, break CT-RULE-7.
func markerProblems(loader jsonschema.URLLoader, files []string) ([]string, error) {
	c := newMarkerCheck(loader, files[0][:strings.LastIndex(files[0], "/")+1])
	for _, f := range files {
		if !c.own(f) {
			return nil, fmt.Errorf("%s is not in %s", f, c.folder)
		}
		doc, err := loader.Load(f)
		if err != nil {
			return nil, err
		}
		// a $defs entry no file refers to is a shape of the version too; walked on its own, a field that a user of the entry requires through an allOf sibling reads as optional there, and so takes a marker
		roots := []place{{f, ""}}
		defs, _ := doc.(map[string]any)["$defs"].(map[string]any)
		for _, name := range sortedNames(defs) {
			roots = append(roots, place{f, ""}.at("$defs", name))
		}
		for _, root := range roots {
			set, err := c.together(root)
			if err != nil {
				return nil, err
			}
			if err := c.value(set, nil, set); err != nil {
				return nil, err
			}
		}
	}
	return c.found, nil
}

func newMarkerCheck(loader jsonschema.URLLoader, folder string) *markerCheck {
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.AssertFormat()
	compiler.UseLoader(loader)
	return &markerCheck{loader: loader, folder: folder, compiler: compiler, walked: map[string]bool{}}
}

func (c *markerCheck) own(file string) bool {
	rest, ok := strings.CutPrefix(file, c.folder)
	return ok && !strings.Contains(rest, "/")
}

// olderVersion is whether file is in another version of the checked version's own product, such as designer/v7 from designer/v8.
func (c *markerCheck) olderVersion(file string) bool {
	if c.folder == "" {
		return false
	}
	product := c.folder[:strings.LastIndex(strings.TrimSuffix(c.folder, "/"), "/")+1]
	return strings.HasPrefix(file, product) && !strings.HasPrefix(file, c.folder)
}

func (c *markerCheck) problem(format string, args ...any) {
	if p := fmt.Sprintf(format, args...); !slices.Contains(c.found, p) {
		c.found = append(c.found, p)
	}
}

// node is the schema object at p; nil for a boolean schema.
func (c *markerCheck) node(p place) (map[string]any, error) {
	doc, err := c.loader.Load(p.file)
	if err != nil {
		return nil, err
	}
	n, err := contracts.Point(doc, p.pointer)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	m, _ := n.(map[string]any)
	return m, nil
}

// together is every schema that holds wherever the schemas at ps hold: each of them, its allOf schemas and its $ref target, followed on.
func (c *markerCheck) together(ps ...place) ([]schema, error) {
	var all []schema
	seen := map[place]bool{}
	var add func(p place) error
	add = func(p place) error {
		if seen[p] {
			return nil
		}
		seen[p] = true
		n, err := c.node(p)
		if err != nil || n == nil {
			return err
		}
		all = append(all, schema{p, n, c.own(p.file)})
		if ref, ok := n["$ref"].(string); ok {
			to, err := resolve(p, ref)
			if err != nil {
				return err
			}
			if c.own(p.file) && c.olderVersion(to.file) {
				c.problem("%s: the $ref %s points into an older version of this product; a new version copies the shapes it takes from its own older versions (Default values 1.4)", p, ref)
			}
			if err := add(to); err != nil {
				return err
			}
		}
		for i := range asList(n["allOf"]) {
			if err := add(p.at("allOf", strconv.Itoa(i))); err != nil {
				return err
			}
		}
		return nil
	}
	for _, p := range ps {
		if err := add(p); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// resolve is the place a $ref in the schema at from names.
func resolve(from place, ref string) (place, error) {
	base, err := url.Parse(from.file)
	if err != nil {
		return place{}, err
	}
	r, err := url.Parse(ref)
	if err != nil {
		return place{}, fmt.Errorf("%s: $ref %s: %w", from, ref, err)
	}
	u := base.ResolveReference(r)
	pointer := u.Fragment
	u.Fragment, u.RawFragment = "", ""
	return place{u.String(), pointer}, nil
}

// value checks the fields of one value: always holds for it, branch holds when one branch is taken, and fresh is what this call added, whose own branches are walked next.
func (c *markerCheck) value(always, branch, fresh []schema) error {
	key := keyOf(always) + "||" + keyOf(branch)
	if c.walked[key] || !slices.ContainsFunc(append(slices.Clip(always), branch...), func(s schema) bool { return s.own }) {
		return nil
	}
	c.walked[key] = true
	required, branchRequired := requiredIn(always), requiredIn(branch)
	fields := map[string][]schema{}
	inAlways := map[string]bool{}
	for i, s := range append(slices.Clip(always), branch...) {
		for _, name := range sortedNames(asMap(s.node["properties"])) {
			fields[name] = append(fields[name], schema{place: s.at("properties", name), own: s.own})
			inAlways[name] = inAlways[name] || i < len(always)
		}
	}
	for _, name := range sortedNames(fields) {
		declared := fields[name]
		// a field is checked where the version's own files declare it; whether it is required is read from every declaration, another folder's too
		var mine []schema
		for _, d := range declared {
			if d.own {
				mine = append(mine, d)
			}
		}
		if len(mine) > 0 {
			if err := c.field(name, mine, required[name] || branchRequired[name] && !inAlways[name]); err != nil {
				return err
			}
		}
		if err := c.below(placesOf(declared)); err != nil {
			return err
		}
	}
	all := append(slices.Clip(always), branch...)
	for _, kw := range belowOnes {
		var ps []place
		for _, s := range all {
			if _, ok := s.node[kw]; ok {
				ps = append(ps, s.at(kw))
			}
		}
		if err := c.below(ps); err != nil {
			return err
		}
	}
	for _, s := range all {
		for i := range asList(s.node["prefixItems"]) {
			if err := c.below([]place{s.at("prefixItems", strconv.Itoa(i))}); err != nil {
				return err
			}
		}
		for _, pattern := range sortedNames(asMap(s.node["patternProperties"])) {
			if err := c.below([]place{s.at("patternProperties", pattern)}); err != nil {
				return err
			}
		}
	}
	var branches []place
	for _, s := range fresh {
		for _, kw := range branchLists {
			for i := range asList(s.node[kw]) {
				branches = append(branches, s.at(kw, strconv.Itoa(i)))
			}
		}
		for _, kw := range branchOnes {
			if _, ok := s.node[kw]; ok {
				branches = append(branches, s.at(kw))
			}
		}
		for _, name := range sortedNames(asMap(s.node["dependentSchemas"])) {
			branches = append(branches, s.at("dependentSchemas", name))
		}
	}
	for _, b := range branches {
		taken, err := c.together(b)
		if err != nil {
			return err
		}
		if err := c.value(always, append(slices.Clip(branch), taken...), taken); err != nil {
			return err
		}
	}
	return nil
}

// below walks the value that the schemas at ps all hold for.
func (c *markerCheck) below(ps []place) error {
	if len(ps) == 0 {
		return nil
	}
	set, err := c.together(ps...)
	if err != nil {
		return err
	}
	return c.value(set, nil, set)
}

// field checks the markers of one field, declared at each of declared, all of the checked version's own.
func (c *markerCheck) field(name string, declared []schema, required bool) error {
	type mark struct {
		key      string
		value    any
		at, decl place
	}
	var marks []mark
	seen := map[string]bool{}
	for _, d := range declared {
		set, err := c.together(d.place)
		if err != nil {
			return err
		}
		for _, s := range set {
			for _, key := range markerKeys {
				if v, ok := s.node[key]; ok && s.own && !seen[s.String()+key] {
					seen[s.String()+key] = true
					marks = append(marks, mark{key, v, s.place, d.place})
				}
			}
		}
	}
	at := declared[0].place
	var keys, marked []string
	for _, m := range marks {
		keys = append(keys, m.key)
		marked = append(marked, m.at.String())
	}
	switch {
	case required && len(marks) > 0:
		c.problem("%s: the required field %q has %s (at %s); a required field has no marker", at, name, strings.Join(keys, ", "), strings.Join(marked, ", "))
	case !required && len(marks) == 0:
		c.problem("%s: the optional field %q has no marker; give it one of default, x-missing: none or x-default", at, name)
	case !required && len(marks) > 1:
		c.problem("%s: the optional field %q has %d markers (%s); it takes exactly one", at, name, len(marks), strings.Join(keys, ", "))
	}
	for _, m := range marks {
		switch m.key {
		case "x-missing":
			if m.value != "none" {
				c.problem("%s: x-missing of %q is %v; it is only ever none", m.at, name, m.value)
			}
		case "x-default":
			if rule, ok := m.value.(string); !ok || !slices.Contains(contracts.DefaultRules, rule) {
				c.problem("%s: x-default of %q names %v, which is no rule in contracts (%s)", m.at, name, m.value, strings.Join(contracts.DefaultRules, ", "))
			}
		case "default":
			if empty(m.value) {
				c.problem("%s: the default of %q is empty; an empty value is x-missing: none", m.at, name)
				continue
			}
			s, err := c.compiler.Compile(m.decl.file + "#" + (&url.URL{Fragment: m.decl.pointer}).EscapedFragment())
			if err != nil {
				return err
			}
			if err := s.Validate(m.value); err != nil {
				value, _ := json.Marshal(m.value)
				c.problem("%s: the default %s of %q does not fit its field: %v", m.at, value, name, err)
			}
		}
	}
	return nil
}

// empty is whether v is no value, an empty list or an empty map, which CT-RULE-7 writes as x-missing: none.
func empty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	}
	return false
}

// requiredIn is every field the schemas of set require.
func requiredIn(set []schema) map[string]bool {
	required := map[string]bool{}
	for _, s := range set {
		for _, r := range asList(s.node["required"]) {
			if name, ok := r.(string); ok {
				required[name] = true
			}
		}
	}
	return required
}

func keyOf(set []schema) string {
	var ps []string
	for _, s := range set {
		ps = append(ps, s.String())
	}
	slices.Sort(ps)
	return strings.Join(ps, "|")
}

func placesOf(set []schema) []place {
	var ps []place
	for _, s := range set {
		ps = append(ps, s.place)
	}
	return ps
}

func sortedNames[V any](m map[string]V) []string {
	var names []string
	for name := range m {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// stepKeepsDefaults is nil when step moves the shortest old file to what its old reading, read, moves to, both as the new version's schema at to reads them (CT-RULE-3, G-CODE-9 bullet 5); else what differs. read must hold all of shortest and write out at least one default more, and what the step gives must fit to.
func stepKeepsDefaults(loader jsonschema.URLLoader, step func([]byte) ([]byte, error), to string, shortest, read []byte) error {
	c := newMarkerCheck(loader, "")
	short, err := decodeNumbers(shortest)
	if err != nil {
		return fmt.Errorf("the shortest file: %w", err)
	}
	full, err := decodeNumbers(read)
	if err != nil {
		return fmt.Errorf("the read file: %w", err)
	}
	if reflect.DeepEqual(short, full) {
		return fmt.Errorf("the read file is the shortest file; it writes out what the old version read for a field the shortest file leaves out")
	}
	if !within(short, full) {
		return fmt.Errorf("the read file does not hold all of the shortest file, each value as it is there")
	}
	schema, err := c.compiler.Compile(to)
	if err != nil {
		return err
	}
	var held [2]any
	for i, old := range [][]byte{shortest, read} {
		moved, err := step(old)
		if err != nil {
			return err
		}
		doc, err := decodeNumbers(moved)
		if err != nil {
			return fmt.Errorf("the step gave no JSON: %w", err)
		}
		if err := schema.Validate(doc); err != nil {
			return fmt.Errorf("what the step gives does not fit %s: %v", to, err)
		}
		set, err := c.together(place{to, ""})
		if err != nil {
			return err
		}
		if held[i], err = c.holds(doc, set); err != nil {
			return err
		}
	}
	if !reflect.DeepEqual(held[0], held[1]) {
		got, _ := json.Marshal(held[0])
		want, _ := json.Marshal(held[1])
		return fmt.Errorf("after the step the shortest file holds\n%s\nbut the old version read it as\n%s", got, want)
	}
	return nil
}

func decodeNumbers(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	err := dec.Decode(&v)
	return v, err
}

// within is whether every field of part is in whole, with the same value or, for a map, one within it.
func within(part, whole any) bool {
	p, ok := part.(map[string]any)
	if !ok {
		return reflect.DeepEqual(part, whole)
	}
	w, ok := whole.(map[string]any)
	if !ok {
		return false
	}
	for name, v := range p {
		if _, ok := w[name]; !ok || !within(v, w[name]) {
			return false
		}
	}
	return true
}

// holds is v as the schemas of set read it: each missing field with a default given it, and each with x-missing: none given the empty list or map its type says. An x-default is left missing, as its rule comes with the shared reader (Default values 1.3), and so are a branch's fields, as which branch holds is not worked out here.
func (c *markerCheck) holds(v any, set []schema) (any, error) {
	switch v := v.(type) {
	case map[string]any:
		fields := map[string][]place{}
		var rest []place
		for _, s := range set {
			for _, name := range sortedNames(asMap(s.node["properties"])) {
				fields[name] = append(fields[name], s.at("properties", name))
			}
			if _, ok := s.node["additionalProperties"]; ok {
				rest = append(rest, s.at("additionalProperties"))
			}
		}
		for name, value := range v {
			ps, ok := fields[name]
			if !ok {
				ps = rest
			}
			below, err := c.together(ps...)
			if err != nil {
				return nil, err
			}
			if v[name], err = c.holds(value, below); err != nil {
				return nil, err
			}
		}
		for name, ps := range fields {
			if _, ok := v[name]; ok {
				continue
			}
			below, err := c.together(ps...)
			if err != nil {
				return nil, err
			}
			if missing, ok := missingValue(below); ok {
				v[name] = missing
			}
		}
	case []any:
		var ps []place
		for _, s := range set {
			if _, ok := s.node["items"]; ok {
				ps = append(ps, s.at("items"))
			}
		}
		below, err := c.together(ps...)
		if err != nil {
			return nil, err
		}
		for i, item := range v {
			if v[i], err = c.holds(item, below); err != nil {
				return nil, err
			}
		}
	}
	return v, nil
}

// missingValue is what a reader of set gives a missing field: its default, or for x-missing: none the empty list or map of its type.
func missingValue(set []schema) (any, bool) {
	for _, s := range set {
		if d, ok := s.node["default"]; ok {
			return d, true
		}
	}
	for _, s := range set {
		if s.node["x-missing"] != "none" {
			continue
		}
		for _, t := range set {
			types := asList(t.node["type"])
			if name, ok := t.node["type"].(string); ok {
				types = []any{name}
			}
			for _, kind := range types {
				switch kind {
				case "array":
					return []any{}, true
				case "object":
					return map[string]any{}, true
				}
			}
		}
	}
	return nil, false
}

// testdataSchemas reads each schema file under testdata/defaults by its $id.
type testdataSchemas map[string]any

func (s testdataSchemas) Load(address string) (any, error) {
	if doc, ok := s[address]; ok {
		return doc, nil
	}
	return nil, fmt.Errorf("no schema %s in testdata/defaults", address)
}

func defaultsTestdata(t *testing.T) testdataSchemas {
	t.Helper()
	s := testdataSchemas{}
	err := filepath.WalkDir(filepath.Join("testdata", "defaults"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, schemaSuffix) {
			doc := readJSON(t, p)
			s[doc.(map[string]any)["$id"].(string)] = doc
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// markerCase is the problems of the testdata/defaults/markers/<version> folder, version being such as good/v1.
func markerCase(t *testing.T, version string) []string {
	t.Helper()
	schemas := defaultsTestdata(t)
	folder := "https://example.test/" + version + "/"
	var files []string
	for id := range schemas {
		if id[:strings.LastIndex(id, "/")+1] == folder {
			files = append(files, id)
		}
	}
	slices.Sort(files)
	if len(files) == 0 {
		t.Fatalf("no schemas in %s", folder)
	}
	problems, err := markerProblems(schemas, files)
	if err != nil {
		t.Fatal(err)
	}
	return problems
}

// wantProblems fails unless got is one problem for each of want, each holding its words.
func wantProblems(t *testing.T, got []string, want ...[]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d problems, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for _, words := range want {
		if !slices.ContainsFunc(got, func(p string) bool {
			return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(p, w) })
		}) {
			t.Errorf("no problem says %q:\n%s", words, strings.Join(got, "\n"))
		}
	}
}

// The good schema reaches its fields through allOf, $ref to another file of its folder, $defs, items and oneOf, and an unmarked field of another folder is not its to mark.
func TestMarkerCheckPassesAGoodSchema(t *testing.T) {
	wantProblems(t, markerCase(t, "good/v1"))
}

func TestMarkerCheckNamesAnOptionalFieldWithNoMarker(t *testing.T) {
	wantProblems(t, markerCase(t, "no-marker/v1"), []string{`defs.schema.json#/$defs/box/properties/colour`, `"colour" has no marker`})
}

func TestMarkerCheckRefusesTwoMarkersOnOneField(t *testing.T) {
	wantProblems(t, markerCase(t, "two-markers/v1"), []string{`"status" has 2 markers (default, x-missing)`})
}

func TestMarkerCheckRefusesAMarkerOnARequiredField(t *testing.T) {
	wantProblems(t, markerCase(t, "required-marker/v1"), []string{`the required field "name" has default`})
}

func TestMarkerCheckRefusesAnUnknownRule(t *testing.T) {
	wantProblems(t, markerCase(t, "unknown-rule/v1"), []string{`x-default of "type" names link-type-by-label, which is no rule`})
}

func TestMarkerCheckRefusesAMissingOtherThanNone(t *testing.T) {
	wantProblems(t, markerCase(t, "bad-missing/v1"), []string{`x-missing of "labels" is empty`})
}

func TestMarkerCheckRefusesADefaultThatDoesNotFit(t *testing.T) {
	wantProblems(t, markerCase(t, "bad-default/v1"),
		[]string{`the default "big" of "size" does not fit its field`, "want integer"},
		[]string{`the default "closed" of "status" does not fit its field`, "one of"})
}

func TestMarkerCheckRefusesAnEmptyDefault(t *testing.T) {
	wantProblems(t, markerCase(t, "empty-default/v1"),
		[]string{`the default of "labels" is empty`},
		[]string{`the default of "spec" is empty`},
		[]string{`the default of "note" is empty`})
}

func TestMarkerCheckChecksAnOwnRestatementOfAnotherFoldersField(t *testing.T) {
	wantProblems(t, markerCase(t, "restated/v1"), []string{`thing.schema.json#/allOf/1/properties/note`, `"note" has no marker`})
}

func TestMarkerCheckRefusesARefIntoAnOlderVersion(t *testing.T) {
	wantProblems(t, markerCase(t, "old-ref/v2"), []string{`thing.schema.json#/properties/size: the $ref ../v1/defs.schema.json#/$defs/size points into an older version`})
}

// The tiny step reads a missing v1 size as small, and v2's default is medium, so a step that keeps what v1 read writes small out.
func TestStepCheckHoldsAStepToWhatTheOldVersionRead(t *testing.T) {
	schemas := defaultsTestdata(t)
	to := "https://example.test/step-check/v2/thing.schema.json"
	shortest := readFile(t, "testdata/defaults/step-check/thing.shortest.json")
	read := readFile(t, "testdata/defaults/step-check/thing.read.json")
	moveTo := func(keepSmall, writeVersion bool) func([]byte) ([]byte, error) {
		return func(v1 []byte) ([]byte, error) {
			var doc map[string]any
			if err := json.Unmarshal(v1, &doc); err != nil {
				return nil, err
			}
			if writeVersion {
				doc["apiVersion"] = "example/thing/v2"
			}
			if _, ok := doc["size"]; !ok && keepSmall {
				doc["size"] = "small"
			}
			return json.Marshal(doc)
		}
	}
	if err := stepKeepsDefaults(schemas, moveTo(true, true), to, shortest, read); err != nil {
		t.Errorf("a step that writes the old default out was refused: %v", err)
	}
	for _, c := range []struct {
		why            string
		step           func([]byte) ([]byte, error)
		shortest, read []byte
		want           string
	}{
		{"a step that lets the new default in", moveTo(false, true), shortest, read, `"size":"medium"`},
		{"a step whose output is not the new version", moveTo(true, false), shortest, read, "does not fit"},
		{"a read file that copies the shortest file", moveTo(true, true), shortest, shortest, "the read file is the shortest file"},
		{"a read file that changes a field of the shortest file", moveTo(true, true), shortest, []byte(`{"apiVersion": "example/thing/v1", "kind": "Other", "size": "small"}`), "does not hold all of the shortest file"},
	} {
		if err := stepKeepsDefaults(schemas, c.step, to, c.shortest, c.read); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s got %v, want an error saying %q", c.why, err, c.want)
		}
	}
}
