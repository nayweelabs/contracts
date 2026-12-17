// Package contracts holds every schema, sample and table of this repository, so a Go app tests its real answers against them.
package contracts

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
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
	compiler    *jsonschema.Compiler
	compiled    map[string]*jsonschema.Schema
	compileErr  error
	// compileMu guards compiler and compiled after the first compile: a fragment is compiled the first time it is asked for, under the write lock; lookups share the read lock.
	compileMu sync.RWMutex
)

// Invalid is a document a schema refused, with each failure as data, so a caller decides by where it failed, never by the text (G-STACK-15).
type Invalid struct {
	// Failures may be incomplete: a key or item unevaluatedProperties or unevaluatedItems refuses shows only once every other failure is fixed.
	Failures []Failure
	cause    *jsonschema.ValidationError
}

// Failure is one place a document breaks its schema.
type Failure struct {
	// Location is the JSON pointer (RFC 6901) of the failing value in the document; "" is the whole document.
	Location string
	// Keyword is the schema keyword that failed, such as "required", "dependentRequired", "not" or "pattern"; "unevaluatedProperties" or "unevaluatedItems" for a key or item those refuse; "" when the schema is literally false elsewhere.
	Keyword string
	// Message says what is wrong, for people; it may change.
	Message string
}

// Error is the validator's own text; an Invalid made outside Validate, such as a test fake, is written from its Failures.
func (e *Invalid) Error() string {
	if e.cause != nil {
		return e.cause.Error()
	}
	var b strings.Builder
	b.WriteString("the document breaks its schema")
	for _, f := range e.Failures {
		b.WriteString("; at '" + f.Location + "': " + f.Message)
	}
	return b.String()
}

// Unwrap gives the validator's own error, so callers that read it keep working; nil for an Invalid made outside Validate.
func (e *Invalid) Unwrap() error {
	if e.cause == nil {
		return nil
	}
	return e.cause
}

// Validate checks doc, a JSON document, against the schema at p, a path in FS with an optional JSON pointer fragment (as in Closure), such as envelope/v1/envelope.schema.json or designer/v3/defs.schema.json#/$defs/document. A document the schema refuses gives an *Invalid; many goroutines may call it at once.
func Validate(p string, doc []byte) error {
	s, err := schemaAt(p)
	if err != nil {
		return err
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		return fmt.Errorf("the document is not JSON: %w", err)
	}
	return invalidOf(s.Validate(value))
}

// invalidOf turns the validator's error into an *Invalid; any other error, or nil, passes through.
func invalidOf(err error) error {
	var cause *jsonschema.ValidationError
	if !errors.As(err, &cause) {
		return err
	}
	return &Invalid{Failures: reported(failures(cause, nil)), cause: cause}
}

// unevaluated are the keywords whose failures hold only when nothing else fails: a failed branch drops its annotations, so its good keys look unevaluated.
var unevaluated = []string{"unevaluatedProperties", "unevaluatedItems"}

// reported is found without repeats, as two allOf paths may check one value, and without the unevaluated failures when any other failure is found. Unevaluated failures alone come sorted by location, as the validator finds them in map order; one whose value holds another is left out, as the failure inside fails its branch and so hides its good keys.
func reported(found []Failure) []Failure {
	var kept []Failure
	for _, f := range found {
		if !slices.Contains(kept, f) {
			kept = append(kept, f)
		}
	}
	if slices.IndexFunc(kept, func(f Failure) bool { return !slices.Contains(unevaluated, f.Keyword) }) < 0 {
		slices.SortStableFunc(kept, func(a, b Failure) int { return strings.Compare(a.Location, b.Location) })
		return slices.DeleteFunc(slices.Clone(kept), func(f Failure) bool {
			return slices.ContainsFunc(kept, func(g Failure) bool { return strings.HasPrefix(g.Location, f.Location+"/") })
		})
	}
	return slices.DeleteFunc(kept, func(f Failure) bool { return slices.Contains(unevaluated, f.Keyword) })
}

// englishText prints a failure's message the way the validator's own error text does.
var englishText = message.NewPrinter(language.English)

// failures appends each leaf of e's tree: the leaves say what failed, the inner nodes only group them. A leaf of extra properties gives one failure per key, at that key, so a caller places each by data alone.
func failures(e *jsonschema.ValidationError, found []Failure) []Failure {
	if len(e.Causes) == 0 {
		var keyword string
		if path := e.ErrorKind.KeywordPath(); len(path) > 0 {
			keyword = path[0]
		} else if _, ok := e.ErrorKind.(*kind.Not); ok {
			// the validator names no keyword path for a failed not
			keyword = "not"
		} else if _, ok := e.ErrorKind.(*kind.FalseSchema); ok {
			// a key unevaluated* refuses fails the false schema at that keyword's own location
			if last := keywordAt(e.SchemaURL); slices.Contains(unevaluated, last) {
				keyword = last
			}
		}
		if extra, ok := e.ErrorKind.(*kind.AdditionalProperties); ok {
			for _, key := range extra.Properties {
				one := &kind.AdditionalProperties{Properties: []string{key}}
				found = append(found, Failure{Location: pointerOf(append(slices.Clip(e.InstanceLocation), key)), Keyword: keyword, Message: one.LocalizedString(englishText)})
			}
			return found
		}
		return append(found, Failure{Location: pointerOf(e.InstanceLocation), Keyword: keyword, Message: e.ErrorKind.LocalizedString(englishText)})
	}
	causes, wanted := branches(e)
	if wanted != nil {
		return append(found, Failure{Location: pointerOf(e.InstanceLocation), Keyword: "type", Message: englishText.Sprintf("got %s, want %s", wanted.Got, listed(wanted.Want))})
	}
	for _, c := range causes {
		found = failures(c, found)
	}
	return found
}

// branches are e's causes, less, for a failed oneOf or anyOf, each branch that only wants another type for the value: it says nothing of what is wrong inside. When every branch is such, wanted is the one type failure that names every type the branches take.
func branches(e *jsonschema.ValidationError) (causes []*jsonschema.ValidationError, wanted *kind.Type) {
	switch e.ErrorKind.(type) {
	case *kind.OneOf, *kind.AnyOf:
	default:
		return e.Causes, nil
	}
	wanted = &kind.Type{}
	for _, c := range e.Causes {
		if !typeMisses(c, e.InstanceLocation, wanted) {
			causes = append(causes, c)
		}
	}
	if len(causes) > 0 {
		return causes, nil
	}
	return nil, wanted
}

// typeMisses tells whether every leaf of e is a type failure at the place at, and adds each such leaf's types to wanted.
func typeMisses(e *jsonschema.ValidationError, at []string, wanted *kind.Type) bool {
	if len(e.Causes) == 0 {
		miss, ok := e.ErrorKind.(*kind.Type)
		if !ok || !slices.Equal(e.InstanceLocation, at) {
			return false
		}
		wanted.Got = miss.Got
		for _, w := range miss.Want {
			if !slices.Contains(wanted.Want, w) {
				wanted.Want = append(wanted.Want, w)
			}
		}
		return true
	}
	for _, c := range e.Causes {
		if !typeMisses(c, at, wanted) {
			return false
		}
	}
	return true
}

// listed names words the way a sentence lists them: "a", "a or b", "a, b or c".
func listed(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
}

// schemaMaps are the keywords whose value maps names to schemas, schemaLists those whose value lists schemas: the token after either is a name or an index, not a schema.
var (
	schemaMaps  = []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas"}
	schemaLists = []string{"allOf", "anyOf", "oneOf", "prefixItems"}
)

// keywordAt is the keyword a schema URL ends at, or "" when its last token is a name or an index, so a property called unevaluatedProperties is not taken for the keyword.
func keywordAt(schemaURL string) string {
	_, fragment, _ := strings.Cut(schemaURL, "#")
	tokens := strings.Split(strings.TrimPrefix(fragment, "/"), "/")
	for i := 0; i < len(tokens); i++ {
		if i == len(tokens)-1 {
			return tokens[i]
		}
		if slices.Contains(schemaMaps, tokens[i]) || slices.Contains(schemaLists, tokens[i]) {
			i++
		}
	}
	return ""
}

// pointerOf writes tokens as a JSON pointer.
func pointerOf(tokens []string) string {
	var b strings.Builder
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	for _, t := range tokens {
		b.WriteString("/" + escape.Replace(t))
	}
	return b.String()
}

// schemaAt is the compiled schema at p; a fragment is compiled by the same compiler as its file, once.
func schemaAt(p string) (*jsonschema.Schema, error) {
	if _, err := schemas(); err != nil {
		return nil, err
	}
	compileMu.RLock()
	s, ok := compiled[p]
	compileMu.RUnlock()
	if ok {
		return s, nil
	}
	compileMu.Lock()
	defer compileMu.Unlock()
	if s, ok := compiled[p]; ok {
		return s, nil
	}
	_, _, root, err := address(p)
	if err != nil {
		return nil, err
	}
	s, err = compiler.Compile(root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	compiled[p] = s
	return s, nil
}

// schemas compiles every schema file once, by its path, so a broken schema fails at the first call: the compiler is not safe for many goroutines, a compiled schema is.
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
		compiler, compiled = c, all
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
