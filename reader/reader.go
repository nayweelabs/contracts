// Package reader is the shared contracts reader (G-CODE-9 bullet 2): it fills a thing's missing fields from its schema's markers (CT-RULE-7), so no product keeps its own default.
//
// A thing is what one command changes and writes back whole (D490): one resource of a design file, one card of a card file, one entry of a list file. It is given as JSON; a product that keeps YAML hands over its thing as JSON and places the fields Full gives with its own writer, so key order and comments are kept.
//
// Branches: Fill follows each anyOf branch a present value meets, the one oneOf branch it meets, and the then or else its if picks, each judged on the value as it was before any field was filled. A value that meets no oneOf branch or more than one is no valid thing, so nothing is filled from that oneOf's branches; the reader does not guess. A missing field's own branches are not followed, as it has no value to judge.
//
// Where a value is read: a present key takes its properties schema and each patternProperties schema whose pattern matches it, and an additionalProperties schema only where neither does, as JSON Schema reads them, schema object by schema object; a list entry takes its prefixItems schema, and items past them. When two schemas read together give one missing field different values, the first one read wins: a schema before its $ref, its allOf and its branches, depth first.
//
// Dynamic anchors: a $dynamicRef is read as a $ref to the anchor it names, and each $dynamicAnchor the root's file holds is the one read in every file the root reaches, branches and their checks included, as JSON Schema reads the outermost resource in the dynamic scope, and evaluation starts at the root. So a product's schema that holds an anchor and refers to a shared schema by $ref fills its own shape where the shared schema's $dynamicRef stands (rule-kit/v3's productActions, D638).
//
// Limits: unevaluatedProperties, unevaluatedItems and dependentSchemas are not followed, so no default inside them is filled; a filled field is left out where a not of the schemas holding for its object refuses it, but no other keyword is judged, nor a not on an object holding it, so a field such a not refuses is still filled; a $ref is read against its file's root $id only, as contracts' schemas set $id nowhere else; a $dynamicAnchor is taken from the root's file, else where its $dynamicRef names it, never from a file between them, and New refuses one in a file between them, as it would be read nowhere; a plain $ref names an $anchor, never a $dynamicAnchor; no anchor is looked for in an enum, const, examples or default value, nor in an x-nw- note (x-nw-default-history, x-nw-replaced, x-nw-removed).
//
// Empty keys: a schema on emptyIsMissing says its files' keys may be written empty (null), as a YAML key with nothing under it is, and read as left out (an app's config.yaml, mankit/v4 app-config and the ones built on it). For such a schema the reader takes out every key written null, at any depth, inside list entries too, before it reads the thing, so Fill, Full, Value, Changes and Same read the key as missing and its rule sees it missing too. A null list entry is no key and is kept. Every other schema gives null its own meaning, so a null there is read as written. A schema is matched by its root's file address, as New is given it, against the listed $ids: Load of a listed file matches, with a fragment too, while another file, or a listed file given to New at another address, does not. Any depth holds while no listed schema gives a null below its top a meaning of its own; one that does needs its own reading before it is listed.
//
// Inputs: what Fill, Full, Changes, MoveUp and Value give depends only on the thing, its schema, the up Step that Fill, Changes, MoveUp and Value take, and Around's plain values: the ids of the findings, the readings answer, the data folder, the project folder and what NW_IMPL_ROOT says. The Step is contracts' own upgrade steps (such as UpgradeDesignerV8), run in turn for an older thing, never product logic. Around holds data only, never a func, and Readings holds JSON values only, what encoding/json decodes into an any (map[string]any, []any, string, float64 or json.Number, bool, nil), never a Go type of a product, so the reader calls back into no product. The caller builds the findings and the readings from the same design as the thing.
//
// Marker names: x-nw-missing and x-nw-default are read, and so are x-missing and x-default, their names in major versions written before them, the same way (CT-RULE-7). The notes x-nw-default-history, x-nw-replaced and x-nw-removed are taken as data and change no reading: config migrate (mankit) reads them, and no call here gives a field's marker.
//
// The calls: Fill reads a thing as its newest version means it, Full gives the fields a command writes into a thing it changed, and MoveUp moves an old thing a command changes to the newest version. Changes says whether setting a field changes what the thing reads as, as a set to the value it already reads as writes nothing. Value gives one field by its pointer as Fill reads it, a field a patternProperties entry gives too, as Fill and Full fill only the fields properties name.
package reader

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.naywee.com/contracts/v2"
	"go.naywee.com/contracts/v2/internal/jsonptr"
)

// Step is an upgrade step from an older version to the newest (CT-RULE-3), as contracts writes them: it holds the older version's defaults, writing out each one the newer version gives another value (G-CODE-9 bullet 5). A contracts step is one version hop; for a thing more than one version back, the caller gives a Step that runs the hops in turn.
type Step func(older []byte) ([]byte, error)

// Around is what a rule asks about the things around the one it fills, given by the product that reads them.
type Around struct {
	// Findings is the ids of the design's things that are findings, each true (link-type-by-ends); nil when no thing is.
	Findings map[string]bool
	// Readings is the readings answer of the same design, decoded from JSON in its contracts shape (designer/v8 config.schema.json readings; bands-from-readings reads its hexagon, the roles cast in each part): JSON values only, what encoding/json decodes (maps of string keys, []any, string, float64 or json.Number, bool, nil), never a Go type; nil when the product reads none.
	Readings map[string]any
	// DataFolder is the product's data folder on this machine (projects-in-data-folder); "" when not known.
	DataFolder string
	// ProjectFolder is the folder of the project the design is in, and ImplRoot what NW_IMPL_ROOT says where the product runs (implementation-root); "" when not known or not set.
	ProjectFolder, ImplRoot string

	// set by fill for the rule it asks: the holder's key in the object holding it ("" in a list or at the root), the objects holding it, nearest first, the missing field's name, the address of the schema that names the rule, and the holder itself, as it sits in the thing, where the rule is given a copy as written
	key, field, schema string
	up                 []map[string]any
	self               map[string]any
}

// inside is around for the value at key name of holder: name, and holder nearest of the objects holding it.
func (a Around) inside(holder map[string]any, name string) Around {
	a.key, a.up = name, append([]map[string]any{holder}, a.up...)
	return a
}

// Field is one field to write into a thing: where, as a JSON pointer (RFC 6901) from the thing's root, and its value, decoded from JSON with numbers as json.Number; json.Number is a string type, so a product's writer must write it as a number, not as a quoted string.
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
	patterns map[string]*regexp.Regexp
	// readsEmptyAsMissing is whether the root's file is on emptyIsMissing, so a key written null reads as left out
	readsEmptyAsMissing bool
}

// emptyIsMissing is the schema files, by their $id, whose descriptions say a key written empty (null) reads the same as left out; the one home of that list, which TestEmptyIsMissingMatchesTheDescriptions ties to the descriptions both ways.
var emptyIsMissing = []string{
	"https://schemas.naywee.com/designer/config/v1/config.schema.json",
	"https://schemas.naywee.com/designer/v4/app-config.schema.json",
	"https://schemas.naywee.com/designer/v7/app-config.schema.json",
	"https://schemas.naywee.com/designer/v8/app-config.schema.json",
	"https://schemas.naywee.com/designer/v9/app-config.schema.json",
	"https://schemas.naywee.com/designer/v10alpha1/app-config.schema.json",
	"https://schemas.naywee.com/mankit/v4/app-config.schema.json",
	"https://schemas.naywee.com/mankit/v5/app-config.schema.json",
	"https://schemas.naywee.com/mankit/v7/app-config.schema.json",
	"https://schemas.naywee.com/mankit/config/v1/config.schema.json",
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
	s := &Schema{docs: map[string]any{}, compiled: map[place]*jsonschema.Schema{}, patterns: map[string]*regexp.Regexp{}}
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
	s.readsEmptyAsMissing = slices.Contains(emptyIsMissing, file)
	if _, err := s.node(s.root); err != nil {
		return nil, err
	}
	if err := s.bind(); err != nil {
		return nil, err
	}
	s.compiler = jsonschema.NewCompiler()
	s.compiler.DefaultDraft(jsonschema.Draft2020)
	s.compiler.UseLoader(loaderOf(s.docs))
	return s, nil
}

// Fill is thing as the newest version reads it: each missing field given its default, by its schema's marker, a key written null counting as missing where the schema says so (Empty keys above). A thing of an older version names its step up, and goes through it first, so it reads with its own version's defaults; up is nil for a thing of the newest version. Nothing is written: the file stays as it is.
// A default value is given as written; a field x-nw-missing: none marks stays missing, as missing and none mean the same, so no object is built from its children's defaults; an x-nw-default gives what its rule works out, or leaves the field missing when the rule gives nothing. A value a not of the schemas holding at that point refuses is never given: the field stays missing. Defaults inside a value apply only where that object or list entry is present, or was given as a default.
func (s *Schema) Fill(thing []byte, up Step, around Around) ([]byte, error) {
	v, err := s.read(thing, up)
	if err != nil {
		return nil, err
	}
	if v, err = s.fill(v, []place{s.root}, "", "", nil, false, around); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// Full is the fields a command writes into a thing of the newest version it changed (D490, G-CODE-9 bullet 3), each missing field that has a value: a default, or what an x-nw-default's rule works out. A field x-nw-missing: none leaves out stays out, as it reads as none either way. A key written null that reads as missing (Empty keys above) is given its default too, so the command writes the default in the null's place and the whole thing is written with its defaults; one x-nw-missing: none marks keeps its null, as null and none read the same. Only missing fields are given, so a field already written is never touched; a given value comes with the defaults inside it filled, so Full of a thing with its fields written gives nothing.
func (s *Schema) Full(thing []byte, around Around) ([]Field, error) {
	v, err := s.decode(thing)
	if err != nil {
		return nil, fmt.Errorf("read thing: %w", err)
	}
	var add []Field
	_, err = s.fill(v, []place{s.root}, "", "", func(how string, f Field) {
		if how != byNone {
			add = append(add, f)
		}
	}, false, around)
	return add, err
}

// MoveUp moves an old thing a command changes to the newest version (G-CODE-9 bullets 3 and 5): moved is the thing after its step up, which writes out each old default the newest version gives another value, and add is what Full gives the moved thing. The command writes moved, then add, in place of the old thing; moved is JSON, written whole, so comments in the old thing are not kept. A moved thing the newest schema refuses is an error, so a step that loses a field is never written.
func (s *Schema) MoveUp(old []byte, up Step, around Around) (moved []byte, add []Field, err error) {
	if up == nil {
		return nil, nil, errors.New("move up needs the step from the thing's version")
	}
	if moved, err = up(old); err != nil {
		return nil, nil, fmt.Errorf("step up: %w", err)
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

// Value is the value the field at pointer, a JSON pointer from the thing's root, reads as, as Fill reads the thing with up and around. A field written is given as written, as Fill keeps it; a key written null reads as missing where the schema says so (Empty keys above), else it is given as null. A missing field takes its properties marker first, as Fill gives it. A missing field no properties names takes the marker of each patternProperties entry whose pattern matches its key, else the additionalProperties one, so a product asks for a key such as mankit/v7's notify.as.<word>.show without the schema listing every word. Its rule runs with the holder and around, as Fill runs it. ok is false when the field reads as none: no marker gives it a value, or it is inside an object or list that is missing, as defaults inside a value apply only where it is present. Only the asked field is made from a pattern: Fill and Full never make a key that no one asked for. A malformed pointer is an error, and so is a list index written with a leading zero, such as /parts/01, as RFC 6901 forbids it.
func (s *Schema) Value(thing []byte, up Step, pointer string, around Around) (value any, ok bool, err error) {
	if _, err := jsonptr.Tokens(pointer); err != nil {
		return nil, false, err
	}
	v, err := s.read(thing, up)
	if err != nil {
		return nil, false, err
	}
	if v, err = s.fill(v, []place{s.root}, "", pointer, nil, false, around); err != nil {
		return nil, false, err
	}
	return jsonptr.At(v, pointer)
}

// Changes is whether setting the field at pointer to value changes what thing reads as, as Fill reads it with up: the thing as Fill reads it before the set against the thing as Fill reads it after, as Same compares them. A set to the value the field already reads as, written or by its default, writes nothing, so the file stays still. A nil value stands for taking the field out, so taking out a missing field, or one written with its default's value, changes nothing; where a key written null reads as missing (Empty keys above), a value that is JSON null takes the field out too, and a key written null inside the value is taken out of it, as Fill would read it; setting a field x-nw-missing: none marks to none (an empty list or map) changes nothing where it reads as none already. A set inside a missing object or list makes it. A malformed pointer is an error.
func (s *Schema) Changes(thing []byte, up Step, pointer string, value any, around Around) (bool, error) {
	tokens, err := jsonptr.Tokens(pointer)
	if err != nil {
		return false, err
	}
	before, err := s.read(thing, up)
	if err != nil {
		return false, err
	}
	text, err := json.Marshal(value)
	if err != nil {
		return false, fmt.Errorf("the value: %w", err)
	}
	want, err := s.decode(text)
	if err != nil {
		return false, fmt.Errorf("the value: %w", err)
	}
	after, err := put(clone(before), tokens, want, value == nil || (s.readsEmptyAsMissing && want == nil))
	if err != nil {
		return false, fmt.Errorf("%s: %w", pointer, err)
	}
	a, err := s.reading(before, around)
	if err != nil {
		return false, err
	}
	b, err := s.reading(after, around)
	if err != nil {
		return false, err
	}
	return !same(a, b), nil
}

// Same is whether two things of the newest version read the same: each as Fill reads it, numbers by value, and a field x-nw-missing: none marks read as none, whether missing or written as none (no value, an empty list or an empty map, CT-RULE-7).
func (s *Schema) Same(a, b []byte, around Around) (bool, error) {
	x, err := s.decode(a)
	if err != nil {
		return false, fmt.Errorf("read thing: %w", err)
	}
	y, err := s.decode(b)
	if err != nil {
		return false, fmt.Errorf("read thing: %w", err)
	}
	if x, err = s.reading(x, around); err != nil {
		return false, err
	}
	if y, err = s.reading(y, around); err != nil {
		return false, err
	}
	return same(x, y), nil
}

// reading is v as Fill reads it, with each field x-nw-missing: none marks taken out where it is none, so missing and none read as one.
func (s *Schema) reading(v any, around Around) (any, error) {
	return s.fill(clone(v), []place{s.root}, "", "", nil, true, around)
}

// put is doc with value set at the pointer's tokens, or the field taken out when remove; a missing object on the way is made, and "-" or the length adds to a list.
func put(doc any, tokens []string, value any, remove bool) (any, error) {
	if len(tokens) == 0 {
		if remove {
			return nil, nil
		}
		return value, nil
	}
	t, rest := tokens[0], tokens[1:]
	switch n := doc.(type) {
	case nil:
		if remove {
			return nil, nil
		}
		return put(map[string]any{}, tokens, value, remove)
	case map[string]any:
		child, ok := n[t]
		if remove && (!ok || len(rest) == 0) {
			delete(n, t)
			return n, nil
		}
		c, err := put(child, rest, value, remove)
		if err != nil {
			return nil, err
		}
		n[t] = c
		return n, nil
	case []any:
		i, err := strconv.Atoi(t)
		if t == "-" {
			i, err = len(n), nil
		}
		if err != nil || i < 0 || i > len(n) || (i == len(n) && remove) {
			if remove {
				return n, nil
			}
			return nil, fmt.Errorf("no list entry %s", t)
		}
		if remove && len(rest) == 0 {
			return append(n[:i], n[i+1:]...), nil
		}
		if i == len(n) {
			n = append(n, nil)
		}
		c, err := put(n[i], rest, value, remove)
		if err != nil {
			return nil, err
		}
		n[i] = c
		return n, nil
	}
	return nil, fmt.Errorf("%s is inside a value that is no object or list", t)
}

// isNone is whether v is none by its type: no value, an empty list or an empty map (CT-RULE-7).
func isNone(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

// same is whether two JSON values are equal, numbers by value.
func same(a, b any) bool {
	switch x := a.(type) {
	case json.Number:
		y, ok := b.(json.Number)
		if !ok {
			return false
		}
		p, okp := new(big.Rat).SetString(string(x))
		q, okq := new(big.Rat).SetString(string(y))
		return okp && okq && p.Cmp(q) == 0
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, has := y[k]
			if !has || !same(v, w) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !same(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

// read is thing decoded, after its step up when it has one.
func (s *Schema) read(thing []byte, up Step) (any, error) {
	if up != nil {
		var err error
		if thing, err = up(thing); err != nil {
			return nil, fmt.Errorf("step up: %w", err)
		}
	}
	v, err := s.decode(thing)
	if err != nil {
		return nil, fmt.Errorf("read thing: %w", err)
	}
	return v, nil
}

// decode is thing decoded, each key written null taken out where the schema reads an empty key as left out.
func (s *Schema) decode(thing []byte) (any, error) {
	v, err := decode(thing)
	if err != nil || !s.readsEmptyAsMissing {
		return v, err
	}
	leaveOutEmpty(v)
	return v, nil
}

// leaveOutEmpty takes every key written null out of v, at any depth, inside list entries too; a null list entry is no key and stays.
func leaveOutEmpty(v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if x == nil {
				delete(t, k)
			} else {
				leaveOutEmpty(x)
			}
		}
	case []any:
		for _, x := range t {
			leaveOutEmpty(x)
		}
	}
}

// The three ways a marker gives a missing field its value (CT-RULE-7), by their x-nw- names.
const (
	byDefault = "default"
	byNone    = "x-nw-missing"
	byRule    = "x-nw-default"
)

// oldName is the name each x-nw- marker has in the major versions written before it (CT-RULE-7), read the same way, so a released folder reads as before.
var oldName = map[string]string{byNone: "x-missing", byRule: "x-default"}

// marker is the value of the marker how in the schema n and the name it is written under: its x-nw- name, else its old one.
func marker(n map[string]any, how string) (value any, name string, ok bool) {
	for _, name := range []string{how, oldName[how]} {
		if v, ok := n[name]; ok {
			return v, name, true
		}
	}
	return nil, "", false
}

// marksNone is whether the schema n says a missing field reads as none.
func marksNone(n map[string]any) bool {
	v, _, _ := marker(n, byNone)
	return v == "none"
}

// fill gives v, read at the schemas ps, each missing field its default, inside every value it holds; ptr is v's pointer, and record, when not nil, is told each missing field and by which marker it reads, with the value it is given after the defaults inside it are filled, but no field inside a value given.
//
// ask is the pointer of one field Value asks for, "" for none: missing and named by no properties, it is filled as a field its holder's patternProperties or additionalProperties give, so only an asked key is ever made from them.
//
// With bare, a present field x-nw-missing: none marks is taken out where it is none, as Same reads it.
func (s *Schema) fill(v any, ps []place, ptr, ask string, record func(how string, f Field), bare bool, around Around) (any, error) {
	set, err := s.together(ps, v, true)
	if err != nil {
		return nil, err
	}
	switch t := v.(type) {
	case map[string]any:
		fields := map[string][]place{}
		for _, sc := range set {
			for _, name := range sortedNames(asMap(sc.node["properties"])) {
				fields[name] = append(fields[name], sc.at("properties", name))
			}
		}
		// properties come first: an asked key a properties entry names is read there alone, as Fill reads it
		if name, ok := strings.CutPrefix(ask, ptr+"/"); ok && !strings.Contains(name, "/") {
			name = jsonptr.Unescape(name)
			_, named := fields[name]
			if _, written := t[name]; !named && !written {
				if fields[name], err = s.keyed(set, name); err != nil {
					return nil, err
				}
			}
		}
		for _, name := range sortedNames(t) {
			below, err := s.keyed(set, name)
			if err != nil {
				return nil, err
			}
			if t[name], err = s.fill(t[name], below, ptr+"/"+jsonptr.Escape(name), ask, record, bare, around.inside(t, name)); err != nil {
				return nil, err
			}
			if bare && isNone(t[name]) {
				marked, err := s.together(below, nil, false)
				if err != nil {
					return nil, err
				}
				if slices.ContainsFunc(marked, func(sc schema) bool { return marksNone(sc.node) }) {
					delete(t, name)
				}
			}
		}
		// fixed values first, so a rule reads the thing with them; every rule reads the holder as it is then, never another rule's value, so one reads whether a field such as a schema's class was written
		var written map[string]any
		for _, rules := range []bool{false, true} {
			if rules {
				written = maps.Clone(t)
			}
			for _, name := range sortedNames(fields) {
				if _, ok := t[name]; ok {
					continue
				}
				at := ptr + "/" + jsonptr.Escape(name)
				fset, err := s.together(fields[name], nil, false)
				if err != nil {
					return nil, err
				}
				asked := around
				asked.field, asked.self = name, t
				how, value, ok, err := missing(fset, written, asked, rules)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", at, err)
				}
				if how == byNone && record != nil {
					record(how, Field{Pointer: at})
				}
				if !ok {
					continue
				}
				if t[name], err = s.fill(clone(value), fields[name], at, ask, nil, bare, around.inside(t, name)); err != nil {
					return nil, err
				}
				// fields are filled in sorted order, so where a not refuses several together, such as not: {required: [a, b]}, the last of them in that order is the one left out
				if refused, err := s.refuses(set, t, name); err != nil {
					return nil, err
				} else if refused {
					delete(t, name)
					continue
				}
				if record != nil {
					record(how, Field{Pointer: at, Value: clone(t[name])})
				}
			}
		}
	case []any:
		for i := range t {
			var below []place
			for _, sc := range set {
				if i < len(asList(sc.node["prefixItems"])) {
					below = append(below, sc.at("prefixItems", strconv.Itoa(i)))
				} else if _, ok := sc.node["items"]; ok {
					below = append(below, sc.at("items"))
				}
			}
			item := around
			item.key = ""
			if t[i], err = s.fill(t[i], below, ptr+"/"+strconv.Itoa(i), ask, record, bare, item); err != nil {
				return nil, err
			}
		}
	}
	return v, nil
}

// refuses is whether a schema in set, the schemas that hold for holder, forbids its field name by its not: the not's schema fails holder without the field and meets it with the field filled in, as a design file's metadata takes no name. Only a not is judged, as it is how a schema refuses a field its properties give.
func (s *Schema) refuses(set []schema, holder map[string]any, name string) (bool, error) {
	value := holder[name]
	for _, sc := range set {
		if _, ok := sc.node["not"]; !ok {
			continue
		}
		with, err := s.meets(sc.at("not"), holder)
		if err != nil || !with {
			if err != nil {
				return false, err
			}
			continue
		}
		delete(holder, name)
		without, err := s.meets(sc.at("not"), holder)
		holder[name] = value
		if err != nil || !without {
			return err == nil, err
		}
	}
	return false, nil
}

// keyed is the schemas a present key name is read at, in set: per schema object, its properties schema and each patternProperties schema whose pattern matches name, else its additionalProperties schema.
func (s *Schema) keyed(set []schema, name string) ([]place, error) {
	var below []place
	for _, sc := range set {
		matched := false
		if _, ok := asMap(sc.node["properties"])[name]; ok {
			below = append(below, sc.at("properties", name))
			matched = true
		}
		for _, pattern := range sortedNames(asMap(sc.node["patternProperties"])) {
			re, err := s.pattern(pattern)
			if err != nil {
				return nil, fmt.Errorf("%s#%s: patternProperties %q: %w", sc.file, sc.pointer, pattern, err)
			}
			if re.MatchString(name) {
				below = append(below, sc.at("patternProperties", pattern))
				matched = true
			}
		}
		if _, ok := sc.node["additionalProperties"]; ok && !matched {
			below = append(below, sc.at("additionalProperties"))
		}
	}
	return below, nil
}

// pattern is the compiled regular expression of a patternProperties key, compiled once.
func (s *Schema) pattern(text string) (*regexp.Regexp, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if re, ok := s.patterns[text]; ok {
		return re, nil
	}
	re, err := regexp.Compile(text)
	if err != nil {
		return nil, err
	}
	s.patterns[text] = re
	return re, nil
}

// missing is what a missing field read at set is given, and by which marker; with rules, only an x-nw-default is asked, else only a default and x-nw-missing: none. holder is the object the field is missing from.
func missing(set []schema, holder map[string]any, around Around, rules bool) (how string, value any, ok bool, err error) {
	for _, sc := range set {
		switch {
		case rules:
			name, written, has := marker(sc.node, byRule)
			if !has {
				continue
			}
			rule, known := ruleOf[fmt.Sprint(name)]
			if !known {
				return "", nil, false, fmt.Errorf("%s names %v, which is no rule in contracts (%s)", written, name, strings.Join(Rules(), ", "))
			}
			around.schema = sc.file
			value, ok := rule(holder, around)
			return byRule, value, ok, nil
		case hasKey(sc.node, byDefault):
			return byDefault, sc.node[byDefault], true, nil
		case marksNone(sc.node):
			// missing means none: the field stays missing, and no value is built from its children's defaults
			return byNone, nil, false, nil
		}
	}
	return "", nil, false, nil
}

// place is one schema: the address of its file and the JSON pointer to it there.
type place struct{ file, pointer string }

func (p place) at(tokens ...string) place {
	for _, t := range tokens {
		p.pointer += "/" + jsonptr.Escape(t)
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
		for _, kw := range []string{"$ref", "$dynamicRef"} {
			if ref, ok := n[kw].(string); ok {
				to, err := s.resolve(p, ref, kw == "$dynamicRef")
				if err != nil {
					return err
				}
				next = append(next, to)
			}
		}
		for i := range asList(n["allOf"]) {
			next = append(next, p.at("allOf", strconv.Itoa(i)))
		}
		if present {
			for _, kw := range []string{"oneOf", "anyOf"} {
				var met []place
				for i := range asList(n[kw]) {
					branch := p.at(kw, strconv.Itoa(i))
					if ok, err := s.meets(branch, v); err != nil {
						return err
					} else if ok {
						met = append(met, branch)
					}
				}
				// a value meeting no oneOf branch or several is invalid: no branch is followed, never a guess
				if kw == "anyOf" || len(met) == 1 {
					next = append(next, met...)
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
	n, ok, err := jsonptr.At(doc, p.pointer)
	if err != nil {
		return nil, fmt.Errorf("%s#%s: %w", p.file, p.pointer, err)
	}
	if !ok {
		return nil, fmt.Errorf("%s#%s: no schema there", p.file, p.pointer)
	}
	m, _ := n.(map[string]any)
	return m, nil
}

// resolve is the place a $ref or $dynamicRef (dynamic) in the schema at from names, against its file's $id: a fragment is a JSON pointer, or the name of an $anchor in that file for a $ref, of a $dynamicAnchor for a $dynamicRef.
func (s *Schema) resolve(from place, ref string, dynamic bool) (place, error) {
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
	if pointer != "" && !strings.HasPrefix(pointer, "/") {
		at, ok := anchored(s.docs[u.String()], "", pointer, dynamic)
		if !ok {
			return place{}, fmt.Errorf("%s#%s: %s names no anchor in %s", from.file, from.pointer, ref, u.String())
		}
		pointer = at
	}
	return place{u.String(), pointer}, nil
}

// bind makes each $dynamicAnchor the root's file holds the one every other file reads: a same-named $dynamicAnchor there takes the root's by $ref, so Fill and the compiled checks of branches both read the root's anchor, as the outermost resource in the dynamic scope wins.
// A $dynamicAnchor in another file is read only when the root's file holds one of its name, or when a $dynamicRef in its own file names it, as the default home of the shape (rule-kit/v3's productActions); one that is neither is read nowhere, as the reader takes no anchor from a file between the root and the $dynamicRef, so it is an error, never left to be passed over (D638).
func (s *Schema) bind() error {
	roots := map[string]string{}
	anchors(s.docs[s.root.file], "", func(name, pointer string, _ map[string]any) {
		if _, ok := roots[name]; !ok {
			roots[name] = pointer
		}
	})
	for _, address := range sortedNames(s.docs) {
		if address == s.root.file {
			continue
		}
		doc := s.docs[address]
		var bound []map[string]any
		var unread error
		anchors(doc, "", func(name, pointer string, n map[string]any) {
			if _, ok := roots[name]; ok {
				bound = append(bound, n)
			} else if !namesDynamic(doc, name) && unread == nil {
				unread = fmt.Errorf("%s#%s: $dynamicAnchor %s is read nowhere: the root's file %s holds none of its name and no $dynamicRef in its own file names it; give it in the root's file", address, pointer, name, s.root.file)
			}
		})
		if unread != nil {
			return unread
		}
		for _, n := range bound {
			name := n["$dynamicAnchor"].(string)
			clear(n)
			n["$dynamicAnchor"] = name
			n["$ref"] = s.root.file + "#" + (&url.URL{Fragment: roots[name]}).EscapedFragment()
		}
	}
	return nil
}

// dataKeywords are the keywords whose values are data, never schemas, so no anchor is looked for in them: a value written there that looks like a schema is not one.
var dataKeywords = map[string]bool{"enum": true, "const": true, "examples": true, "default": true, "x-nw-default-history": true, "x-nw-replaced": true, "x-nw-removed": true}

// nameKeywords are the keywords whose values map names to schemas, so a key there is a name, never a keyword, and a property called default is still a schema.
var nameKeywords = map[string]bool{"properties": true, "patternProperties": true, "$defs": true, "definitions": true, "dependentSchemas": true}

// subschemas calls visit with each schema object in the schema v, at pointer, v first, in key order; it goes into a schema's own schemas only where visit gives true, and never into a data keyword's value.
func subschemas(v any, pointer string, visit func(pointer string, n map[string]any) bool) {
	switch t := v.(type) {
	case map[string]any:
		if !visit(pointer, t) {
			return
		}
		for _, k := range sortedNames(t) {
			if dataKeywords[k] {
				continue
			}
			at := pointer + "/" + jsonptr.Escape(k)
			if named, ok := t[k].(map[string]any); ok && nameKeywords[k] {
				for _, name := range sortedNames(named) {
					subschemas(named[name], at+"/"+jsonptr.Escape(name), visit)
				}
				continue
			}
			subschemas(t[k], at, visit)
		}
	case []any:
		for i, x := range t {
			subschemas(x, pointer+"/"+strconv.Itoa(i), visit)
		}
	}
}

// anchors calls found with each schema object under v, at pointer, that holds a $dynamicAnchor, in key order; it goes no deeper into one that does.
func anchors(v any, pointer string, found func(name, pointer string, n map[string]any)) {
	subschemas(v, pointer, func(at string, n map[string]any) bool {
		if name, ok := n["$dynamicAnchor"].(string); ok {
			found(name, at, n)
			return false
		}
		return true
	})
}

// namesDynamic is whether a $dynamicRef in the schema v names the anchor name in its own file: the ref resolved against the file's $id, so "#name", "kit.schema.json#name" and the full address all name it.
func namesDynamic(v any, name string) bool {
	doc, _ := v.(map[string]any)
	id, _ := doc["$id"].(string)
	base, err := url.Parse(id)
	if err != nil {
		return false
	}
	self := *base
	self.Fragment, self.RawFragment = "", ""
	named := false
	subschemas(v, "", func(_ string, n map[string]any) bool {
		ref, _ := n["$dynamicRef"].(string)
		u, err := url.Parse(ref)
		if err != nil || ref == "" {
			return !named
		}
		to := base.ResolveReference(u)
		fragment := to.Fragment
		to.Fragment, to.RawFragment = "", ""
		if fragment == name && to.String() == self.String() {
			named = true
		}
		return !named
	})
	return named
}

// anchored is the pointer to the schema object in v that names anchor: by $dynamicAnchor for a $dynamicRef (dynamic), by $anchor alone for a $ref, so a plain $ref never lands on a dynamic anchor.
func anchored(v any, pointer, anchor string, dynamic bool) (string, bool) {
	key := "$anchor"
	if dynamic {
		key = "$dynamicAnchor"
	}
	found, ok := "", false
	subschemas(v, pointer, func(at string, n map[string]any) bool {
		if !ok && n[key] == anchor {
			found, ok = at, true
		}
		return !ok
	})
	return found, ok
}

// decode is the one JSON value in b, numbers as json.Number; anything after it is an error.
func decode(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("more after the JSON value")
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
