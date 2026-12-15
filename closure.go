package contracts

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
)

// Closure is the schema at p, a path in FS with an optional JSON pointer fragment such as designer/v3/defs.schema.json#/$defs/document, and every schema it reaches by $ref: root is the $id of p's file with the fragment, and schemas holds each reached file's text by its $id, and also by the released address a $ref names it by when that differs (CT-RULE-1 keeps such a $ref's text), so a reader follows every $ref without contracts.
func Closure(p string) (root string, schemas map[string]json.RawMessage, err error) {
	file, fragment, hasFragment := strings.Cut(p, "#")
	id, doc, err := read(file)
	if err != nil {
		return "", nil, err
	}
	root = id
	if hasFragment {
		if err := point(doc, fragment); err != nil {
			return "", nil, fmt.Errorf("%s: %w", p, err)
		}
		root += "#" + fragment
	}
	ids, err := idIndex()
	if err != nil {
		return "", nil, err
	}
	schemas = map[string]json.RawMessage{}
	todo := []string{id}
	for len(todo) > 0 {
		address := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if _, done := schemas[address]; done {
			continue
		}
		file, ok := ids[address]
		if !ok {
			file = strings.TrimPrefix(address, releasedBase)
		}
		id, doc, err := read(file)
		if err != nil {
			return "", nil, err
		}
		text, err := FS.ReadFile(file)
		if err != nil {
			return "", nil, err
		}
		_, done := schemas[id]
		schemas[address], schemas[id] = text, text
		if done {
			continue
		}
		for _, ref := range refs(doc, nil) {
			next, err := target(id, ref, ids)
			if err != nil {
				return "", nil, fmt.Errorf("%s: %w", file, err)
			}
			if next != "" {
				todo = append(todo, next)
			}
		}
	}
	return root, schemas, nil
}

// idIndex maps every schema's $id to its path in FS, read once: a $ref names a schema by its $id.
var idIndex = sync.OnceValues(func() (map[string]string, error) {
	ids := map[string]string{}
	err := fs.WalkDir(FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, schemaSuffix) || path.Base(path.Dir(p)) == "samples" {
			return err
		}
		id, _, err := read(p)
		ids[id] = p
		return err
	})
	return ids, err
})

// target is the address of the file ref names, resolved against the $id base, or "" when ref stays in base's own file.
func target(base, ref string, ids map[string]string) (string, error) {
	b, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	r, err := url.Parse(ref)
	if err != nil {
		return "", fmt.Errorf("$ref %s: %w", ref, err)
	}
	u := b.ResolveReference(r)
	u.Fragment, u.RawFragment = "", ""
	address := u.String()
	if address == base {
		return "", nil
	}
	if _, ok := ids[address]; ok || strings.HasPrefix(address, releasedBase) {
		return address, nil
	}
	return "", fmt.Errorf("$ref %s: no schema %s in contracts", ref, address)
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

// point checks that the JSON pointer fragment names a part of doc, so a root never names what is not there.
func point(doc any, fragment string) error {
	if fragment == "" {
		return nil
	}
	if !strings.HasPrefix(fragment, "/") {
		return fmt.Errorf("the fragment %q is not a JSON pointer", fragment)
	}
	node := doc
	for _, token := range strings.Split(fragment[1:], "/") {
		token = strings.NewReplacer("~1", "/", "~0", "~").Replace(token)
		switch n := node.(type) {
		case map[string]any:
			next, ok := n[token]
			if !ok {
				return fmt.Errorf("nothing at %s", fragment)
			}
			node = next
		case []any:
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(n) {
				return fmt.Errorf("nothing at %s", fragment)
			}
			node = n[i]
		default:
			return fmt.Errorf("nothing at %s", fragment)
		}
	}
	return nil
}
