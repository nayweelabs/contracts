// Package reader is the shared contracts reader (G-CODE-9 bullet 2): it fills a thing's missing fields from its schema's markers (CT-RULE-7), so no product keeps its own default.
//
// A thing is what one command changes and writes back whole (D490): one resource of a design file, one card of a card file, one entry of a list file. It is given as JSON; a product that keeps YAML hands over its thing as JSON and places the fields Full gives with its own writer, so key order and comments are kept.
//
// Three calls: Fill reads a thing as its newest version means it, Full gives the fields a command writes into a thing it changed, and MoveUp moves an old thing a command changes to the newest version. Changes says whether setting a field changes what the thing reads as, as a set to the value it already reads as writes nothing.
package reader

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.naywee.com/contracts/v2"
)

// Step is an upgrade step from an older version to the next (CT-RULE-3), as contracts writes them: it holds the older version's defaults, writing out each one the newer version gives another value (G-CODE-9 bullet 5).
type Step func(older []byte) ([]byte, error)

// Around is what a rule asks about the things around the one it fills, given by the product that reads them.
type Around struct {
	// Finding says whether the thing with this id is a finding (link-type-by-ends); nil when no thing is.
	Finding func(id string) bool
}

// Field is one field to write into a thing: where, as a JSON pointer (RFC 6901) from the thing's root, and its value, decoded from JSON with numbers as json.Number.
type Field struct {
	Pointer string
	Value   any
}

// Schema is the newest version's schema of one kind of thing, with every schema it reaches.
type Schema struct {
	root     place
	docs     map[string]any
	compiler *jsonschema.Compiler
	mu       sync.Mutex
	compiled map[place]*jsonschema.Schema
}

// Load is the schema at p in contracts, a path with an optional JSON pointer fragment as contracts.Closure takes it, such as designer/v7/defs.schema.json#/$defs/link.
func Load(p string) (*Schema, error) {
	root, schemas, err := contracts.Closure(p)
	if err != nil {
		return nil, err
	}
	return New(root, schemas)
}

// New is the schema at root, an address with an optional fragment, read from schemas, each schema file's text by its address, as contracts.Closure gives them.
func New(root string, schemas map[string]json.RawMessage) (*Schema, error) {
	s := &Schema{docs: map[string]any{}, compiled: map[place]*jsonschema.Schema{}}
	for address, text := range schemas {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", address, err)
		}
		s.docs[address] = doc
	}
	file, fragment, _ := strings.Cut(root, "#")
	pointer, err := url.PathUnescape(fragment)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", root, err)
	}
	s.root = place{file, pointer}
	if _, err := s.node(s.root); err != nil {
		return nil, err
	}
	s.compiler = jsonschema.NewCompiler()
	s.compiler.DefaultDraft(jsonschema.Draft2020)
	s.compiler.UseLoader(loaderOf(s.docs))
	return s, nil
}

// Fill is thing as the newest version reads it: each missing field given its default, by its schema's marker. A thing of an older version names its step up, and goes through it first, so it reads with its own version's defaults; up is nil for a thing of the newest version. Nothing is written: the file stays as it is.
// A default value is given as written; x-missing: none gives an empty list or map by the field's type, and leaves any other field missing, as it has no value; an x-default gives what its rule works out, or leaves the field missing when the rule gives nothing.
func (s *Schema) Fill(thing []byte, up Step, around Around) ([]byte, error) {
	v, err := s.read(thing, up)
	if err != nil {
		return nil, err
	}
	if v, err = s.fill(v, []place{s.root}, "", nil, around); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// Full is the fields a command writes into a thing of the newest version it changed (D490, G-CODE-9 bullet 3), each missing field that has a value: a default, or what an x-default's rule works out. A field x-missing: none leaves out stays out, as it reads as none either way. Only missing fields are given, so a field already written is never touched; a field inside a given value is not given again.
func (s *Schema) Full(thing []byte, around Around) ([]Field, error) {
	v, err := decode(thing)
	if err != nil {
		return nil, err
	}
	var add []Field
	_, err = s.fill(v, []place{s.root}, "", func(f Field) { add = append(add, f) }, around)
	return add, err
}

// MoveUp moves an old thing a command changes to the newest version (G-CODE-9 bullets 3 and 5): moved is the thing after its step up, which writes out each old default the newest version gives another value, and add is what Full gives the moved thing. The command writes moved, then add, in place of the old thing. A moved thing the newest schema refuses is an error, so a step that loses a field is never written.
func (s *Schema) MoveUp(old []byte, up Step, around Around) (moved []byte, add []Field, err error) {
	if up == nil {
		return nil, nil, errors.New("move up needs the step from the thing's version")
	}
	if moved, err = up(old); err != nil {
		return nil, nil, err
	}
	v, err := decode(moved)
	if err != nil {
		return nil, nil, fmt.Errorf("the step gave no JSON: %w", err)
	}
	compiled, err := s.compile(s.root)
	if err != nil {
		return nil, nil, err
	}
	if err := compiled.Validate(v); err != nil {
		return nil, nil, fmt.Errorf("the moved thing breaks the newest schema: %w", err)
	}
	if add, err = s.Full(moved, around); err != nil {
		return nil, nil, err
	}
	return moved, add, nil
}

// Changes is whether setting the field at pointer to value changes what thing reads as, as Fill reads it with up. A set to the value the field already reads as, written or by its default, writes nothing, so the file stays still.
func (s *Schema) Changes(thing []byte, up Step, pointer string, value any, around Around) (bool, error) {
	filled, err := s.Fill(thing, up, around)
	if err != nil {
		return false, err
	}
	doc, err := decode(filled)
	if err != nil {
		return false, err
	}
	now, ok := at(doc, pointer)
	if !ok {
		return true, nil
	}
	text, err := json.Marshal(value)
	if err != nil {
		return false, err
	}
	want, err := decode(text)
	if err != nil {
		return false, err
	}
	return !reflect.DeepEqual(now, want), nil
}

// read is thing decoded, after its step up when it has one.
func (s *Schema) read(thing []byte, up Step) (any, error) {
	if up != nil {
		var err error
		if thing, err = up(thing); err != nil {
			return nil, err
		}
	}
	return decode(thing)
}

// The three ways a marker gives a missing field its value (CT-RULE-7).
const (
	byDefault = "default"
	byNone    = "x-missing"
	byRule    = "x-default"
)

// fill gives v, read at the schemas ps, each missing field its default, inside every value it holds; ptr is v's pointer, and record, when not nil, is told each field given a value, but none inside a value given.
func (s *Schema) fill(v any, ps []place, ptr string, record func(Field), around Around) (any, error) {
	set, err := s.together(ps, v, true)
	if err != nil {
		return nil, err
	}
	switch t := v.(type) {
	case map[string]any:
		fields := map[string][]place{}
		var rest []place
		for _, sc := range set {
			for _, name := range sortedNames(asMap(sc.node["properties"])) {
				fields[name] = append(fields[name], sc.at("properties", name))
			}
			if _, ok := sc.node["additionalProperties"]; ok {
				rest = append(rest, sc.at("additionalProperties"))
			}
		}
		for _, name := range sortedNames(t) {
			below, ok := fields[name]
			if !ok {
				below = rest
			}
			if t[name], err = s.fill(t[name], below, ptr+"/"+escape(name), record, around); err != nil {
				return nil, err
			}
		}
		// fixed values first, so a rule reads the thing with them
		for _, rules := range []bool{false, true} {
			for _, name := range sortedNames(fields) {
				if _, ok := t[name]; ok {
					continue
				}
				fset, err := s.together(fields[name], nil, false)
				if err != nil {
					return nil, err
				}
				how, value, ok, err := missing(fset, t, around, rules)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", ptr+"/"+escape(name), err)
				}
				if !ok {
					continue
				}
				if record != nil && how != byNone {
					record(Field{Pointer: ptr + "/" + escape(name), Value: clone(value)})
				}
				if t[name], err = s.fill(clone(value), fields[name], ptr+"/"+escape(name), nil, around); err != nil {
					return nil, err
				}
			}
		}
	case []any:
		var items []place
		for _, sc := range set {
			if _, ok := sc.node["items"]; ok {
				items = append(items, sc.at("items"))
			}
		}
		for i := range t {
			if t[i], err = s.fill(t[i], items, ptr+"/"+strconv.Itoa(i), record, around); err != nil {
				return nil, err
			}
		}
	}
	return v, nil
}

// missing is what a missing field read at set is given, and by which marker; with rules, only an x-default is asked, else only a default and x-missing: none. holder is the object the field is missing from.
func missing(set []schema, holder map[string]any, around Around, rules bool) (how string, value any, ok bool, err error) {
	for _, sc := range set {
		switch {
		case rules:
			name, has := sc.node[byRule]
			if !has {
				continue
			}
			rule, known := ruleOf[fmt.Sprint(name)]
			if !known {
				return "", nil, false, fmt.Errorf("x-default names %v, which is no rule in contracts (%s)", name, strings.Join(Rules(), ", "))
			}
			value, ok := rule(holder, around)
			return byRule, value, ok, nil
		case hasKey(sc.node, byDefault):
			return byDefault, sc.node[byDefault], true, nil
		case sc.node[byNone] == "none":
			for _, t := range set {
				for _, typ := range typesOf(t.node["type"]) {
					switch typ {
					case "array":
						return byNone, []any{}, true, nil
					case "object":
						return byNone, map[string]any{}, true, nil
					}
				}
			}
			return byNone, nil, false, nil
		}
	}
	return "", nil, false, nil
}

func typesOf(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		var out []string
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// place is one schema: the address of its file and the JSON pointer to it there.
type place struct{ file, pointer string }

func (p place) at(tokens ...string) place {
	for _, t := range tokens {
		p.pointer += "/" + escape(t)
	}
	return p
}

// schema is a schema object at its place.
type schema struct {
	place
	node map[string]any
}

// together is every schema that holds for a value wherever the schemas at ps hold: each of them, its allOf schemas and its $ref target, and, when the value is there (present), each oneOf or anyOf branch it meets and the then or else its if gives, followed on.
func (s *Schema) together(ps []place, v any, present bool) ([]schema, error) {
	var all []schema
	seen := map[place]bool{}
	var add func(p place) error
	add = func(p place) error {
		if seen[p] {
			return nil
		}
		seen[p] = true
		n, err := s.node(p)
		if err != nil || n == nil {
			return err
		}
		all = append(all, schema{p, n})
		var next []place
		if ref, ok := n["$ref"].(string); ok {
			to, err := s.resolve(p, ref)
			if err != nil {
				return err
			}
			next = append(next, to)
		}
		for i := range asList(n["allOf"]) {
			next = append(next, p.at("allOf", strconv.Itoa(i)))
		}
		if present {
			for _, kw := range []string{"oneOf", "anyOf"} {
				for i := range asList(n[kw]) {
					branch := p.at(kw, strconv.Itoa(i))
					if ok, err := s.meets(branch, v); err != nil {
						return err
					} else if ok {
						next = append(next, branch)
					}
				}
			}
			if _, ok := n["if"]; ok {
				met, err := s.meets(p.at("if"), v)
				if err != nil {
					return err
				}
				if _, then := n["then"]; met && then {
					next = append(next, p.at("then"))
				}
				if _, els := n["else"]; !met && els {
					next = append(next, p.at("else"))
				}
			}
		}
		for _, q := range next {
			if err := add(q); err != nil {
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

// meets is whether v, as read before any field is filled, meets the schema at p.
func (s *Schema) meets(p place, v any) (bool, error) {
	compiled, err := s.compile(p)
	if err != nil {
		return false, err
	}
	return compiled.Validate(v) == nil, nil
}

func (s *Schema) compile(p place) (*jsonschema.Schema, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.compiled[p]; ok {
		return c, nil
	}
	address := p.file
	if p.pointer != "" {
		address += "#" + (&url.URL{Fragment: p.pointer}).EscapedFragment()
	}
	c, err := s.compiler.Compile(address)
	if err != nil {
		return nil, err
	}
	s.compiled[p] = c
	return c, nil
}

// node is the schema object at p; nil for a boolean schema.
func (s *Schema) node(p place) (map[string]any, error) {
	doc, ok := s.docs[p.file]
	if !ok {
		return nil, fmt.Errorf("no schema %s", p.file)
	}
	n, ok := at(doc, p.pointer)
	if !ok {
		return nil, fmt.Errorf("%s#%s: no schema there", p.file, p.pointer)
	}
	m, _ := n.(map[string]any)
	return m, nil
}

// resolve is the place a $ref in the schema at from names, against its file's $id.
func (s *Schema) resolve(from place, ref string) (place, error) {
	baseText := from.file
	if doc, ok := s.docs[from.file].(map[string]any); ok {
		if id, ok := doc["$id"].(string); ok {
			baseText = id
		}
	}
	base, err := url.Parse(baseText)
	if err != nil {
		return place{}, err
	}
	r, err := url.Parse(ref)
	if err != nil {
		return place{}, fmt.Errorf("%s#%s: $ref %s: %w", from.file, from.pointer, ref, err)
	}
	u := base.ResolveReference(r)
	pointer := u.Fragment
	u.Fragment, u.RawFragment = "", ""
	return place{u.String(), pointer}, nil
}

// at is the value at pointer in doc.
func at(doc any, pointer string) (any, bool) {
	if pointer == "" {
		return doc, true
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, false
	}
	unescape := strings.NewReplacer("~1", "/", "~0", "~")
	for _, t := range strings.Split(pointer[1:], "/") {
		t = unescape.Replace(t)
		switch n := doc.(type) {
		case map[string]any:
			v, ok := n[t]
			if !ok {
				return nil, false
			}
			doc = v
		case []any:
			i, err := strconv.Atoi(t)
			if err != nil || i < 0 || i >= len(n) {
				return nil, false
			}
			doc = n[i]
		default:
			return nil, false
		}
	}
	return doc, true
}

func escape(token string) string { return strings.NewReplacer("~", "~0", "/", "~1").Replace(token) }

func decode(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// clone is a deep copy of a JSON value, so a filled value never shares a schema's default.
func clone(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = clone(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = clone(x)
		}
		return out
	}
	return v
}

func hasKey(m map[string]any, key string) bool { _, ok := m[key]; return ok }

func asList(v any) []any { l, _ := v.([]any); return l }

// sortedNames is the keys of m, sorted; none when m is no map.
func sortedNames[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }

// loaderOf reads each schema by its address.
type loaderOf map[string]any

func (l loaderOf) Load(address string) (any, error) {
	if doc, ok := l[address]; ok {
		return doc, nil
	}
	return nil, fmt.Errorf("no schema %s", address)
}
