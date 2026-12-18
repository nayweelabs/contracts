package contracts

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Closure is the schema at p, a path in FS with an optional JSON pointer fragment (RFC 6901, percent-encoded as in a URI) such as designer/v3/defs.schema.json#/$defs/document, and every schema it reaches by $ref: root is the $id of p's file with the fragment, and schemas holds each reached file's text by its $id, and also by the released address a $ref names it by when that differs (CT-RULE-1 keeps such a $ref's text), so a reader follows every $ref without contracts. A fragment root reaches only what its part of the file reaches.
func Closure(p string) (root string, schemas map[string]json.RawMessage, err error) {
	f, pointer, root, err := address(p)
	if err != nil {
		return "", nil, err
	}
	schemas = map[string]json.RawMessage{}
	// A part is one place a $ref names: the walk follows what each part holds, so it takes no more than the root reaches.
	type part struct{ address, pointer string }
	walked := map[part]bool{}
	todo := []part{{f.id, pointer}}
	for len(todo) > 0 {
		at := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if walked[at] {
			continue
		}
		walked[at] = true
		f, err := locate(at.address)
		if err != nil {
			return "", nil, err
		}
		schemas[at.address], schemas[f.id] = f.text, f.text
		doc, err := f.doc()
		if err != nil {
			return "", nil, err
		}
		node, err := point(doc, at.pointer)
		if err != nil {
			return "", nil, fmt.Errorf("%s#%s: %w", f.path, at.pointer, err)
		}
		base, err := url.Parse(f.id)
		if err != nil {
			return "", nil, fmt.Errorf("%s: %w", f.path, err)
		}
		for _, ref := range refs(node, nil) {
			r, err := url.Parse(ref)
			if err != nil {
				return "", nil, fmt.Errorf("%s: $ref %s: %w", f.path, ref, err)
			}
			u := base.ResolveReference(r)
			next := part{pointer: u.Fragment}
			u.Fragment, u.RawFragment = "", ""
			next.address = u.String()
			if _, err := locate(next.address); err != nil {
				return "", nil, fmt.Errorf("%s: $ref %s: %w", f.path, ref, err)
			}
			todo = append(todo, next)
		}
	}
	return root, schemas, nil
}

// address is the file of p, a path in FS with an optional JSON pointer fragment, the fragment's pointer, and p as an address: the file's $id with the fragment, which must name a schema in the file.
func address(p string) (f *indexedSchema, pointer, root string, err error) {
	file, fragment, _ := strings.Cut(p, "#")
	idx, err := index()
	if err != nil {
		return nil, "", "", err
	}
	f, ok := idx.byPath[file]
	if !ok {
		return nil, "", "", fmt.Errorf("no schema %s in contracts", file)
	}
	pointer, err = url.PathUnescape(fragment)
	if err != nil {
		return nil, "", "", fmt.Errorf("%s: %w", p, err)
	}
	doc, err := f.doc()
	if err != nil {
		return nil, "", "", err
	}
	node, err := point(doc, pointer)
	if err != nil {
		return nil, "", "", fmt.Errorf("%s: %w", p, err)
	}
	if !schemaPlace(pointer, node) {
		return nil, "", "", fmt.Errorf("%s: %s is not a schema", p, pointer)
	}
	root = f.id
	if pointer != "" {
		root += "#" + (&url.URL{Fragment: pointer}).EscapedFragment()
	}
	return f, pointer, root, nil
}

// refs appends every $ref value in node to found.
func refs(node any, found []string) []string {
	switch n := node.(type) {
	case map[string]any:
		for k, v := range n {
			if s, ok := v.(string); ok && k == "$ref" {
				found = append(found, s)
				continue
			}
			found = refs(v, found)
		}
	case []any:
		for _, v := range n {
			found = refs(v, found)
		}
	}
	return found
}

// point is the part of doc the JSON pointer names, so a root never names what is not there.
func point(doc any, pointer string) (any, error) {
	if pointer == "" {
		return doc, nil
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, fmt.Errorf("the fragment %q is not a JSON pointer", pointer)
	}
	node := doc
	for _, token := range tokensOf(pointer) {
		switch n := node.(type) {
		case map[string]any:
			next, ok := n[token]
			if !ok {
				return nil, fmt.Errorf("nothing at %s", pointer)
			}
			node = next
		case []any:
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(n) {
				return nil, fmt.Errorf("nothing at %s", pointer)
			}
			node = n[i]
		default:
			return nil, fmt.Errorf("nothing at %s", pointer)
		}
	}
	return node, nil
}

// tokensOf is a JSON pointer's tokens, unescaped.
func tokensOf(pointer string) []string {
	if pointer == "" {
		return nil
	}
	tokens := strings.Split(pointer[1:], "/")
	for i, t := range tokens {
		tokens[i] = strings.NewReplacer("~1", "/", "~0", "~").Replace(t)
	}
	return tokens
}

// Draft 2020-12 keywords by what their value holds: one schema, an array of schemas, or schemas by name.
var (
	oneSchema    = map[string]bool{"items": true, "additionalProperties": true, "unevaluatedItems": true, "unevaluatedProperties": true, "not": true, "if": true, "then": true, "else": true, "contains": true, "propertyNames": true, "contentSchema": true}
	schemaArray  = map[string]bool{"allOf": true, "anyOf": true, "oneOf": true, "prefixItems": true}
	schemasByKey = map[string]bool{"$defs": true, "definitions": true, "properties": true, "patternProperties": true, "dependentSchemas": true}
)

// schemaPlace reports whether node, at pointer in a schema file, is a schema: an object or boolean reached through schema keywords only, so a fragment one token short (#/$defs) never validates nothing.
func schemaPlace(pointer string, node any) bool {
	const schema, many, other = 0, 1, 2
	at := schema
	for _, t := range tokensOf(pointer) {
		switch {
		case at == many:
			at = schema
		case at == schema && oneSchema[t]:
			at = schema
		case at == schema && (schemaArray[t] || schemasByKey[t]):
			at = many
		default:
			at = other
		}
	}
	switch node.(type) {
	case map[string]any, bool:
		return at == schema
	}
	return false
}
