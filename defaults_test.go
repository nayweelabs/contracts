package contracts_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.naywee.com/contracts/v2"
	"go.naywee.com/contracts/v2/reader"
)

// defaultsOn is each new version the default marker checks hold for (CT-RULE-7, G-CODE-9), the one place they are turned on: its folder, such as designer/v8, and the key in steps of its upgrade step from the version before, "" for a product's first version or an alpha, whose data needs no step (CT-RULE-3); a version with two steps, as designer/v8 has one for its answers and one for the design files it reads, is listed for each. A version is listed once it is in, so contracts' CI stays green until then.
// added is each field, by its dotted path, that the new version adds with a default saying what the old version did with no field at all, so the new version reads it into a moved file the old one read as none: rule-kit/v3's spec.enabled, true, as every rule-kit/v1 and v2 rule is on (design 5.8).
var defaultsOn = []struct {
	version, step string
	added         map[string]any
}{
	{"envelope/v4", "envelope/v3-v4", nil},
	{"apiversion/v3", "apiversion/v2-v3", nil},
	{"event/v3", "event/v2-v3", nil},
	{"problem/v3", "problem/v2-v3", nil},
	{"designer/v8", "designer/v7-v8", nil},
	{"designer/v8", "design-file/v5-v6", nil},
	{"designer/v9", "designer/v8-v9", nil},
	{"designer/v9", "design-file/v6-v7", nil},
	{"designer/v10alpha1", "", nil},
	{"rule-kit/v3", "rule-kit/v2-v3", ruleOn},
	{"rule-kit/v3", "rule-kit/v1-v3", ruleOn},
	{"mankit/v7", "mankit/v5-v7", nil},
	{"mankit/v7", "mankit/v6-v7", nil},
	{"mankit/v7", "mankit-file/v5-v7", nil},
	{"mankit/v7", "mankit/v4-v7", nil},
	{"mankit/v7", "mankit-file/v4-v7", nil},
	{"mankit/config/v1", "", nil},
	{"designer/config/v1", "", nil},
}

// ruleOn is rule-kit/v3's spec.enabled, which no rule-kit/v1 or v2 rule has, every one being on.
var ruleOn = map[string]any{"spec.enabled": true}

// Each listed version's own schema files keep CT-RULE-7, and its upgrade step keeps what the old version read (CT-RULE-3): each testdata/defaults/steps/<step>/<case>.shortest.json, an old file with only what it needs, beside <case>.read.json, that file with every old default written out.
// A shortest file with an empty <case>.reads-none beside it instead is one the old version reads no value into: every field it leaves out reads as none there, so the step must let no default in either. A shortest file with neither fails, so the weaker check is always asked for by name.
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
				schema, err := reader.Load(s.to(kindOf(t, readFile(t, p))))
				if err != nil {
					t.Fatal(err)
				}
				if err := stepCase(schema, s.step, p, on.added); err != nil {
					t.Errorf("%s: %v", p, err)
				}
			}
		})
	}
}

// markerKeys are CT-RULE-7's three markers, each saying what a reader uses for a missing optional field, with the names of major versions written before x-nw- (CT-RULE-7).
var markerKeys = []string{"default", "x-nw-missing", "x-nw-default", "x-missing", "x-default"}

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

// markerCheck holds one version's own schema files to CT-RULE-7; a $ref into another folder is read for what it requires and declares, never checked, as those shapes are checked once their own new version is listed. So mankit's shapes a designer version refers to, such as mankit/v5's in designer/v8, are left out: mankit/v5 is released and takes no markers.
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
			if err := c.value(set, nil, set, nil); err != nil {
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

// value checks the fields of one value: always holds for it, branch holds when one branch is taken, fresh is what this call added, whose own branches are walked next, and deferred is the fields an earlier path left to this one, judged here as fresh.
//
// A field is judged per walk path, once: on the path whose newest schemas (fresh) declare it, unless a branch walked next declares it too. Then it is judged in every branch, with every declaration on that branch's path, the branches that do not declare it too, so a field declared more than once on one path takes exactly one marker across them and no path leaves it unjudged. Where the branches do not cover every case (an anyOf, a then without its else or an else without its then, a dependentSchemas entry), the path that takes none of them judges it as well. A field required on a path needs no marker there; a marker is refused only where the schema declaring it requires it, so a shared shape may mark a field that one of its users requires through a branch, an allOf sibling or an if/then.
func (c *markerCheck) value(always, branch, fresh []schema, deferred []string) error {
	key := keyOf(always) + "||" + keyOf(branch) + "||" + strings.Join(deferred, ",")
	if c.walked[key] || !slices.ContainsFunc(append(slices.Clip(always), branch...), func(s schema) bool { return s.own }) {
		return nil
	}
	c.walked[key] = true
	// a then whose if always holds on this path, as a kind's const meets the if's, is no branch: the path holds it
	path := append(slices.Clip(always), branch...)
	for _, s := range fresh {
		if _, ok := s.node["then"]; !ok || !sureIf(asMap(s.node["if"]), path) || slices.ContainsFunc(path, func(p schema) bool { return p.place == s.at("then") }) {
			continue
		}
		taken, err := c.together(s.at("then"))
		if err != nil {
			return err
		}
		return c.value(append(slices.Clip(always), taken...), branch, append(slices.Clip(fresh), taken...), deferred)
	}
	var branches [][]schema
	covered := true
	for _, s := range fresh {
		var ps []place
		for _, kw := range branchLists {
			for i := range asList(s.node[kw]) {
				ps = append(ps, s.at(kw, strconv.Itoa(i)))
			}
		}
		sure := sureIf(asMap(s.node["if"]), path)
		_, then := s.node["then"]
		_, otherwise := s.node["else"]
		if len(asList(s.node["anyOf"])) > 0 || (then != otherwise && !sure) || len(asMap(s.node["dependentSchemas"])) > 0 {
			covered = false
		}
		for _, kw := range branchOnes {
			if _, ok := s.node[kw]; ok && !sure {
				ps = append(ps, s.at(kw))
			}
		}
		for _, name := range sortedNames(asMap(s.node["dependentSchemas"])) {
			ps = append(ps, s.at("dependentSchemas", name))
		}
		for _, b := range ps {
			taken, err := c.together(b)
			if err != nil {
				return err
			}
			// where a then holds, its if does, so a field the if requires is there
			if b == s.at("then") {
				if req, ok := asMap(s.node["if"])["required"]; ok {
					taken = append(taken, schema{s.at("if"), map[string]any{"required": req}, s.own})
				}
			}
			branches = append(branches, taken)
		}
	}
	declaredIn := func(set []schema) map[string]bool {
		names := map[string]bool{}
		for _, s := range set {
			for name := range asMap(s.node["properties"]) {
				names[name] = true
			}
		}
		return names
	}
	isFresh, later := declaredIn(fresh), map[string]bool{}
	for _, name := range deferred {
		isFresh[name] = true
	}
	for _, taken := range branches {
		for name := range declaredIn(taken) {
			later[name] = true
		}
	}
	required, branchRequired := requiredIn(always), requiredIn(branch)
	fields := map[string][]schema{}
	inAlways := map[string]bool{}
	selfRequired := map[place]bool{}
	for i, s := range append(slices.Clip(always), branch...) {
		for _, name := range sortedNames(asMap(s.node["properties"])) {
			at := s.at("properties", name)
			fields[name] = append(fields[name], schema{place: at, own: s.own})
			inAlways[name] = inAlways[name] || i < len(always)
			selfRequired[at] = slices.Contains(asList(s.node["required"]), any(name))
		}
	}
	for _, name := range sortedNames(fields) {
		// judged on an earlier path, or in every branch next with every declaration there, and here too where the branches leave a case out
		if !isFresh[name] || later[name] && covered {
			continue
		}
		declared := fields[name]
		// a field is checked where the version's own files declare it; whether it is required is read from every declaration, another folder's too
		var mine []schema
		for _, d := range declared {
			if d.own {
				mine = append(mine, d)
			}
		}
		if len(mine) > 0 {
			if err := c.field(name, mine, required[name] || branchRequired[name] && !inAlways[name], selfRequired); err != nil {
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
			// a pattern's key is never asked by name, so only its x-nw-default or x-default is checked here: the rule must be one contracts has
			set, err := c.together(s.at("patternProperties", pattern))
			if err != nil {
				return err
			}
			for _, x := range set {
				for _, key := range []string{"x-nw-default", "x-default"} {
					if v, ok := x.node[key]; ok && x.own {
						if rule, ok := v.(string); !ok || !slices.Contains(reader.Rules(), rule) {
							c.problem("%s: %s of the pattern %q names %v, which is no rule in contracts (%s)", x.place, key, pattern, v, strings.Join(reader.Rules(), ", "))
						}
					}
				}
			}
			if err := c.below([]place{s.at("patternProperties", pattern)}); err != nil {
				return err
			}
		}
	}
	var next []string
	for _, name := range sortedNames(fields) {
		if isFresh[name] && later[name] {
			next = append(next, name)
		}
	}
	for _, taken := range branches {
		if err := c.value(always, append(slices.Clip(branch), taken...), taken, next); err != nil {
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
	return c.value(set, nil, set, nil)
}

// field checks the markers of one field, declared at each of declared, all of the checked version's own; selfRequired says which declarations sit in a schema that itself requires the field.
func (c *markerCheck) field(name string, declared []schema, required bool, selfRequired map[place]bool) error {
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
	var keys, marked, refused []string
	for _, m := range marks {
		keys = append(keys, m.key)
		marked = append(marked, m.at.String())
		if selfRequired[m.decl] {
			refused = append(refused, m.key)
		}
	}
	switch {
	case required && len(refused) > 0:
		keys = refused
		c.problem("%s: the required field %q has %s (at %s); a required field has no marker", at, name, strings.Join(keys, ", "), strings.Join(marked, ", "))
	case !required && len(marks) == 0:
		c.problem("%s: the optional field %q has no marker; give it one of default, x-nw-missing: none or x-nw-default", at, name)
	case !required && len(marks) > 1:
		c.problem("%s: the optional field %q has %d markers (%s); it takes exactly one", at, name, len(marks), strings.Join(keys, ", "))
	}
	for _, m := range marks {
		switch m.key {
		case "x-nw-missing", "x-missing":
			if m.value != "none" {
				c.problem("%s: %s of %q is %v; it is only ever none", m.at, m.key, name, m.value)
			}
		case "x-nw-default", "x-default":
			if rule, ok := m.value.(string); !ok || !slices.Contains(reader.Rules(), rule) {
				c.problem("%s: %s of %q names %v, which is no rule in contracts (%s)", m.at, m.key, name, m.value, strings.Join(reader.Rules(), ", "))
			}
		case "default":
			if empty(m.value) {
				c.problem("%s: the default of %q is empty; an empty value is x-nw-missing: none", m.at, name)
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

// empty is whether v is no value, an empty list or an empty map, which CT-RULE-7 writes as x-nw-missing: none.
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

// sureIf says whether the if always holds for a value of set: it says only properties, each a const, and required, and set gives each of them the same const and requires each field the if requires.
func sureIf(cond map[string]any, set []schema) bool {
	props := asMap(cond["properties"])
	if len(props) == 0 {
		return false
	}
	for k := range cond {
		if k != "properties" && k != "required" && k != "description" {
			return false
		}
	}
	required := requiredIn(set)
	for name, p := range props {
		want, ok := asMap(p)["const"]
		if !ok || !slices.ContainsFunc(set, func(s schema) bool {
			got, ok := asMap(asMap(s.node["properties"])[name])["const"]
			return ok && reflect.DeepEqual(got, want)
		}) {
			return false
		}
	}
	for _, r := range asList(cond["required"]) {
		if name, ok := r.(string); !ok || !required[name] {
			return false
		}
	}
	return true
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

// stepKeepsDefaults is nil when step moves the shortest old file to what its old reading, read, moves to, both as the shared reader reads them at the new version's schema (CT-RULE-3, G-CODE-9 bullet 5); else what differs. read must hold all of shortest and write out at least one default more, and what the step gives must fit the new version, as MoveUp holds it to.
func stepKeepsDefaults(schema *reader.Schema, step func([]byte) ([]byte, error), shortest, read []byte) error {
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
	var moved, held [2][]byte
	for i, old := range [][]byte{shortest, read} {
		var err error
		if moved[i], _, err = schema.MoveUp(old, step, reader.Around{}); err != nil {
			return err
		}
		if held[i], err = schema.Fill(moved[i], nil, reader.Around{}); err != nil {
			return err
		}
	}
	// a field x-missing: none marks reads as none whether missing or written as none, so the two are compared as the reader reads them
	same, err := schema.Same(moved[0], moved[1], reader.Around{})
	if err != nil {
		return err
	}
	if !same {
		return fmt.Errorf("after the step the shortest file holds\n%s\nbut the old version read it as\n%s", held[0], held[1])
	}
	return nil
}

// stepCase checks one shortest file of a step by what lies beside it: its <case>.read.json, by stepKeepsDefaults, or an empty <case>.reads-none, by stepAddsNoDefault; neither, or both, is an error, so leaving a file out never picks the weaker check.
func stepCase(schema *reader.Schema, step func([]byte) ([]byte, error), shortestPath string, added map[string]any) error {
	base := strings.TrimSuffix(shortestPath, ".shortest.json")
	old, err := os.ReadFile(shortestPath)
	if err != nil {
		return err
	}
	read, readErr := os.ReadFile(base + ".read.json")
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return readErr
	}
	_, noneErr := os.Stat(base + ".reads-none")
	if noneErr != nil && !errors.Is(noneErr, fs.ErrNotExist) {
		return noneErr
	}
	hasRead, readsNone := readErr == nil, noneErr == nil
	switch {
	case hasRead && readsNone:
		return fmt.Errorf("both %s.read.json and %s.reads-none: say one, what the old version reads in or that it reads nothing", base, base)
	case hasRead:
		return stepKeepsDefaults(schema, step, old, read)
	case readsNone:
		return stepAddsNoDefault(schema, step, old, added)
	}
	return fmt.Errorf("neither %s.read.json, the file with every old default written out, nor %s.reads-none, saying the old version reads nothing in", base, base)
}

// stepAddsNoDefault is nil when step moves shortest, an old file its old version reads no value into, to a file the new version reads no value into either: Fill of the moved file gives nothing it does not hold but a field of added, at its value, that the old version had no field for; else what came in.
func stepAddsNoDefault(schema *reader.Schema, step func([]byte) ([]byte, error), shortest []byte, added map[string]any) error {
	moved, _, err := schema.MoveUp(shortest, step, reader.Around{})
	if err != nil {
		return err
	}
	held, err := schema.Fill(moved, nil, reader.Around{})
	if err != nil {
		return err
	}
	a, err := decodeNumbers(moved)
	if err != nil {
		return err
	}
	b, err := decodeNumbers(held)
	if err != nil {
		return err
	}
	for path, value := range added {
		keys := strings.Split(path, ".")
		if _, written := fieldAt(a, keys); written {
			continue
		}
		if in, ok := fieldAt(b, keys[:len(keys)-1]); ok {
			if m, ok := in.(map[string]any); ok && reflect.DeepEqual(m[keys[len(keys)-1]], value) {
				delete(m, keys[len(keys)-1])
			}
		}
	}
	if !reflect.DeepEqual(a, b) {
		return fmt.Errorf("after the step the new version reads defaults into the shortest file, which the old version read as none:\n%s", held)
	}
	return nil
}

// fieldAt is the value at keys inside v, each key a map's, and whether there is one.
func fieldAt(v any, keys []string) (any, bool) {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = m[k]; !ok {
			return nil, false
		}
	}
	return v, true
}

func decodeNumbers(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	err := dec.Decode(&v)
	return v, err
}

// within is whether every field of part is in whole, with the same value or, for a map, one within it, and for a list, the same number of items, each within its partner, so a default an old version reads inside a list item, such as rule-kit/v2's empty data of an event action, can be written out.
func within(part, whole any) bool {
	if items, ok := part.([]any); ok {
		all, ok := whole.([]any)
		if !ok || len(all) != len(items) {
			return false
		}
		for i := range items {
			if !within(items[i], all[i]) {
				return false
			}
		}
		return true
	}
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

// A shape's field marked for its optional uses passes where a user requires it, through an allOf sibling, an if/then or a oneOf branch: a field required on a path needs no marker there, and only a marker in a schema that itself requires the field is refused.
func TestMarkerCheckLetsAUserRequireAMarkedField(t *testing.T) {
	wantProblems(t, markerCase(t, "required-by-user/v1"))
}

// A field declared twice on one path, at the top and in an if/then, takes one marker across both, and so does each field inside it; the path where the if fails has only the top one, so that one carries it.
func TestMarkerCheckTakesOneMarkerAcrossAFieldDeclaredTwice(t *testing.T) {
	wantProblems(t, markerCase(t, "declared-twice/v1"))
	wantProblems(t, markerCase(t, "declared-twice-marked/v1"),
		[]string{`"note" has 2 markers (x-missing, x-missing)`},
		[]string{`"text" has 2 markers (x-missing, x-missing)`})
}

// A field a branch declares again is judged in every branch, and where the branches leave a case out, on the path that takes none: an unmarked note that one oneOf branch marks is unmarked in the other, and one a then marks is unmarked where its if fails.
func TestMarkerCheckJudgesADeferredFieldOnEveryPath(t *testing.T) {
	wantProblems(t, markerCase(t, "hole-oneof/v1"), []string{`thing.schema.json#/properties/note`, `"note" has no marker`})
	wantProblems(t, markerCase(t, "hole-then/v1"), []string{`thing.schema.json#/properties/note`, `"note" has no marker`})
}

// An entry of prefixItems is a value of its own, walked as items is.
func TestMarkerCheckWalksPrefixItems(t *testing.T) {
	wantProblems(t, markerCase(t, "prefix-items/v1"), []string{`thing.schema.json#/prefixItems/0/properties/note`, `"note" has no marker`})
}

// A then whose if always holds, as the thing's const kind meets it, is part of the path, not a branch: the field it declares again takes its one marker there, and its else is never walked.
func TestMarkerCheckFoldsAThenWhoseIfAlwaysHolds(t *testing.T) {
	wantProblems(t, markerCase(t, "sure-if/v1"))
}

// Where a then holds its if does, so a field the if requires needs no marker in the then.
func TestMarkerCheckReadsAFieldTheIfRequiresAsRequired(t *testing.T) {
	wantProblems(t, markerCase(t, "if-required/v1"))
}

func TestMarkerCheckRefusesAnUnknownRule(t *testing.T) {
	wantProblems(t, markerCase(t, "unknown-rule/v1"), []string{`x-default of "type" names link-type-by-label, which is no rule`})
}

// A patternProperties entry's x-default names a rule as a field's does; the entry that names one is not refused.
func TestMarkerCheckRefusesAnUnknownRuleOnAPattern(t *testing.T) {
	wantProblems(t, markerCase(t, "unknown-rule-pattern/v1"), []string{`patternProperties/^colour`, `x-default of the pattern "^colour\\.[a-z]+$" names colour-by-label, which is no rule`})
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
	to := "https://example.test/step-check/v2/thing.schema.json"
	schema, err := reader.New(to, map[string]json.RawMessage{to: readFile(t, "testdata/defaults/step-check/v2/thing.schema.json")})
	if err != nil {
		t.Fatal(err)
	}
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
	if err := stepKeepsDefaults(schema, moveTo(true, true), shortest, read); err != nil {
		t.Errorf("a step that writes the old default out was refused: %v", err)
	}
	readNone := []byte(`{"apiVersion": "example/thing/v1", "kind": "Thing", "size": "small", "labels": []}`)
	if err := stepKeepsDefaults(schema, moveTo(true, true), shortest, readNone); err != nil {
		t.Errorf("a read file that writes out a none field as empty was refused: %v", err)
	}
	for _, c := range []struct {
		why            string
		step           func([]byte) ([]byte, error)
		shortest, read []byte
		want           string
	}{
		{"a step that lets the new default in", moveTo(false, true), shortest, read, `"size":"medium"`},
		{"a step whose output is not the new version", moveTo(true, false), shortest, read, "breaks the newest schema"},
		{"a read file that copies the shortest file", moveTo(true, true), shortest, shortest, "the read file is the shortest file"},
		{"a read file that changes a field of the shortest file", moveTo(true, true), shortest, []byte(`{"apiVersion": "example/thing/v1", "kind": "Other", "size": "small"}`), "does not hold all of the shortest file"},
	} {
		if err := stepKeepsDefaults(schema, c.step, c.shortest, c.read); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s got %v, want an error saying %q", c.why, err, c.want)
		}
	}
}

// A shortest file with no read file is one the old version reads no value into: a step that keeps it so passes, and one that lets v2's medium in is refused, unless size is named as a field v2 adds with medium its default.
func TestStepCheckHoldsAStepThatAddsNoDefault(t *testing.T) {
	to := "https://example.test/step-check/v2/thing.schema.json"
	schema, err := reader.New(to, map[string]json.RawMessage{to: readFile(t, "testdata/defaults/step-check/v2/thing.schema.json")})
	if err != nil {
		t.Fatal(err)
	}
	up := func(v1 []byte) ([]byte, error) {
		var doc map[string]any
		if err := json.Unmarshal(v1, &doc); err != nil {
			return nil, err
		}
		doc["apiVersion"] = "example/thing/v2"
		return json.Marshal(doc)
	}
	if err := stepAddsNoDefault(schema, up, readFile(t, "testdata/defaults/step-check/thing.read.json"), nil); err != nil {
		t.Errorf("a step whose file reads no default was refused: %v", err)
	}
	if err := stepAddsNoDefault(schema, up, readFile(t, "testdata/defaults/step-check/thing.shortest.json"), nil); err == nil || !strings.Contains(err.Error(), `"size":"medium"`) {
		t.Errorf("a step that lets the new default in got %v, want an error naming size medium", err)
	}
	if err := stepAddsNoDefault(schema, up, readFile(t, "testdata/defaults/step-check/thing.shortest.json"), map[string]any{"size": "medium"}); err != nil {
		t.Errorf("a field v2 adds, named with its default, was refused: %v", err)
	}
	if err := stepAddsNoDefault(schema, up, readFile(t, "testdata/defaults/step-check/thing.shortest.json"), map[string]any{"size": "small"}); err == nil || !strings.Contains(err.Error(), `"size":"medium"`) {
		t.Errorf("a field named with another value than its default got %v, want an error naming size medium", err)
	}
}

// A shortest file is checked only by what is beside it: a read file or a reads-none mark picks the check, and neither or both fails rather than picking one.
func TestStepCheckAsksForAReadFileOrReadsNone(t *testing.T) {
	to := "https://example.test/step-check/v2/thing.schema.json"
	schema, err := reader.New(to, map[string]json.RawMessage{to: readFile(t, "testdata/defaults/step-check/v2/thing.schema.json")})
	if err != nil {
		t.Fatal(err)
	}
	up := func(v1 []byte) ([]byte, error) {
		var doc map[string]any
		if err := json.Unmarshal(v1, &doc); err != nil {
			return nil, err
		}
		doc["apiVersion"] = "example/thing/v2"
		if _, ok := doc["size"]; !ok {
			doc["size"] = "small"
		}
		return json.Marshal(doc)
	}
	small := readFile(t, "testdata/defaults/step-check/thing.read.json")
	bare := readFile(t, "testdata/defaults/step-check/thing.shortest.json")
	for _, c := range []struct {
		name     string
		shortest []byte
		files    map[string][]byte
		wantWord string
	}{
		{"neither", small, map[string][]byte{}, "neither"},
		{"both", bare, map[string][]byte{"a.read.json": small, "a.reads-none": nil}, "both"},
		{"reads none", small, map[string][]byte{"a.reads-none": nil}, ""},
		{"a read file", bare, map[string][]byte{"a.read.json": small}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "a.shortest.json"), c.shortest, 0o600); err != nil {
				t.Fatal(err)
			}
			for name, b := range c.files {
				if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := stepCase(schema, up, filepath.Join(dir, "a.shortest.json"), nil)
			if c.wantWord == "" && err != nil {
				t.Errorf("refused: %v", err)
			}
			if c.wantWord != "" && (err == nil || !strings.Contains(err.Error(), c.wantWord)) {
				t.Errorf("got %v, want an error saying %q", err, c.wantWord)
			}
		})
	}
}
