// Package contracts holds every schema, sample and table of this repository, so a Go app tests its real answers against them.
package contracts

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// FS is every schema (<dir>/<version>/<name>.schema.json), sample (<dir>/<version>/samples/<name>.json) and table (<dir>/<version>/<name>.yaml).
//
//go:embed */v*/*.schema.json */v*/samples/*.json */v*/*.yaml
var FS embed.FS

const schemaSuffix = ".schema.json"

// releasedBase is the address base of the versions released before schemas.naywee.com. A released schema's relative $ref keeps its released text (CT-RULE-1), so it can name a file of a later version by this base: designer/v1 agent-instructions-show names designer/v2's agent-instructions so.
const releasedBase = "https://github.com/ElderlyGate/contracts/"

// loader reads a schema a compiler did not get by its $id (locate). A compiler that adds FS's schemas by their $id uses it (UseLoader), so every released $ref resolves.
var loader jsonschema.URLLoader = releasedLoader{}

type releasedLoader struct{}

func (releasedLoader) Load(url string) (any, error) {
	f, err := locate(url)
	if err != nil {
		return nil, err
	}
	return f.doc, nil
}

var (
	compileOnce sync.Once
	compiled    map[string]*jsonschema.Schema
	compileErr  error
)

// Validate checks doc, a JSON document, against the schema at path in FS, such as envelope/v1/envelope.schema.json; many goroutines may call it at once.
func Validate(schema string, doc []byte) error {
	all, err := schemas()
	if err != nil {
		return err
	}
	s, ok := all[schema]
	if !ok {
		return fmt.Errorf("no schema %s in contracts", schema)
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		return fmt.Errorf("the document is not JSON: %w", err)
	}
	return s.Validate(value)
}

// schemas compiles every schema once, by its path: the compiler is not safe for many goroutines, a compiled schema is.
func schemas() (map[string]*jsonschema.Schema, error) {
	compileOnce.Do(func() {
		c := jsonschema.NewCompiler()
		c.DefaultDraft(jsonschema.Draft2020)
		c.AssertFormat()
		c.UseLoader(loader)
		idx, err := index()
		if err != nil {
			compileErr = err
			return
		}
		for _, f := range idx.byPath {
			if err := c.AddResource(f.id, f.doc); err != nil {
				compileErr = err
				return
			}
		}
		all := map[string]*jsonschema.Schema{}
		for p, f := range idx.byPath {
			s, err := c.Compile(f.id)
			if err != nil {
				compileErr = fmt.Errorf("%s: %w", p, err)
				return
			}
			all[p] = s
		}
		compiled = all
	})
	return compiled, compileErr
}

// indexedSchema is one schema file of FS: its path, its $id, its text and that text parsed.
type indexedSchema struct {
	path, id string
	text     []byte
	doc      any
}

// schemaIndex is every schema file of FS by its path and by its $id.
type schemaIndex struct {
	byPath, byID map[string]*indexedSchema
}

// index reads every schema file of FS once; Validate's compiler and Closure both look schemas up in it.
var index = sync.OnceValues(func() (schemaIndex, error) {
	idx := schemaIndex{byPath: map[string]*indexedSchema{}, byID: map[string]*indexedSchema{}}
	err := fs.WalkDir(FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, schemaSuffix) || path.Base(path.Dir(p)) == "samples" {
			return err
		}
		text, err := FS.ReadFile(p)
		if err != nil {
			return err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		id, _ := doc.(map[string]any)["$id"].(string)
		if id == "" {
			return fmt.Errorf("%s: no $id", p)
		}
		if other, ok := idx.byID[id]; ok {
			return fmt.Errorf("%s: $id %s is also %s's", p, id, other.path)
		}
		f := &indexedSchema{path: p, id: id, text: text, doc: doc}
		idx.byPath[p], idx.byID[id] = f, f
		return nil
	})
	return idx, err
})

// locate is the schema file at address: the file with that $id, or else, for an address under the released base, the file at the same path in FS.
func locate(address string) (*indexedSchema, error) {
	idx, err := index()
	if err != nil {
		return nil, err
	}
	if f, ok := idx.byID[address]; ok {
		return f, nil
	}
	if p, ok := strings.CutPrefix(address, releasedBase); ok {
		if f, ok := idx.byPath[p]; ok {
			return f, nil
		}
	}
	return nil, fmt.Errorf("no schema %s in contracts", address)
}
