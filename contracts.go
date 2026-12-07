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

// loader reads a schema a compiler did not get by its $id: an address under the released base is the file at the same path in FS. A compiler that adds FS's schemas by their $id uses it (UseLoader), so every released $ref resolves.
var loader jsonschema.URLLoader = releasedLoader{}

type releasedLoader struct{}

func (releasedLoader) Load(url string) (any, error) {
	p, ok := strings.CutPrefix(url, releasedBase)
	if !ok {
		return nil, fmt.Errorf("no schema %s in contracts", url)
	}
	_, doc, err := read(p)
	return doc, err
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
		ids := map[string]string{}
		compileErr = fs.WalkDir(FS, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, schemaSuffix) || path.Base(path.Dir(p)) == "samples" {
				return err
			}
			id, doc, err := read(p)
			if err != nil {
				return err
			}
			ids[p] = id
			return c.AddResource(id, doc)
		})
		if compileErr != nil {
			return
		}
		all := map[string]*jsonschema.Schema{}
		for p, id := range ids {
			s, err := c.Compile(id)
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

// read is the schema at p and its $id.
func read(p string) (string, any, error) {
	data, err := FS.ReadFile(p)
	if err != nil {
		return "", nil, fmt.Errorf("no schema %s in contracts: %w", p, err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", p, err)
	}
	id, _ := doc.(map[string]any)["$id"].(string)
	if id == "" {
		return "", nil, fmt.Errorf("%s: no $id", p)
	}
	return id, doc, nil
}
