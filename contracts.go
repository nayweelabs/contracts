// Package contracts holds every schema, sample and table of this repository, so a Go app tests its real answers against them.
package contracts

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"go.naywee.com/contracts/v2/internal/jsonptr"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// FS is every schema (<dir>/<version>/<name>.schema.json), sample (<dir>/<version>/samples/<name>.json), table (<dir>/<version>/<name>.yaml) and built-in table (<dir>/<version>/builtins.json, what a product gives that the reader's rules fill from), and each app's settings file schema and samples (<app>/config/<version>/config.schema.json, <app>/config/<version>/samples/config.json).
//
//go:embed */v*/*.schema.json */v*/samples/*.json */v*/*.yaml */v*/builtins.json */config/v*/*.schema.json */config/v*/samples/*.json
var FS embed.FS

const schemaSuffix = ".schema.json"

// releasedBase is the address base of the versions released before schemas.naywee.com. A released schema's relative $ref keeps its released text (CT-RULE-1), so it can name a file of a later version by this base: designer/v1 agent-instructions-show names designer/v2's agent-instructions so.
const releasedBase = "https://github.com/ElderlyGate/contracts/"

// VersionForm is a contract version's name, such as v3, v3alpha1 or v3beta2, as a regular expression without anchors, so an app builds its own matches from it; apiversion/v3/version.schema.json's version definition is its one home and says what it means (CT-RULE-1).
const VersionForm = `v[0-9]+((alpha|beta)[0-9]+)?`

// ApiVersionForm is an apiVersion, <org>/<app>/<family>/<version> such as naywee/designer/design/v8alpha1, built from VersionForm, as a regular expression without anchors; apiversion/v3/version.schema.json's apiVersion definition is its one home.
const ApiVersionForm = `[a-z][a-z0-9-]*/[a-z][a-z0-9-]*/[a-z][a-z0-9-]*/` + VersionForm

// loader reads a schema a compiler did not get by its $id (locate). A compiler that adds FS's schemas by their $id uses it (UseLoader), so every released $ref resolves.
var loader jsonschema.URLLoader = releasedLoader{}

type releasedLoader struct{}

func (releasedLoader) Load(url string) (any, error) {
	f, err := locate(url)
	if err != nil {
		return nil, err
	}
	return f.doc()
}

var (
	// compiled holds each schema Validate has compiled, by the path it was asked for.
	compiled = map[string]*jsonschema.Schema{}
	// compileMu guards compiled and the compiler: the compiler is not safe for many goroutines, so a schema is compiled under the write lock; lookups share the read lock.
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
	return validated(s, doc, func(base string) any {
		doc, _ := loader.Load(base)
		return doc
	})
}

// ValidateIn checks doc against the schema files a caller gives, as Validate checks its own.
// root is the $id of one of files, with an optional JSON pointer fragment.
// files is each schema file's text by its absolute $id, as Closure gives them.
// A key is the file's own $id, or an alias Closure gives next to it, such as a released address; any other key is refused.
// A $ref that files do not hold is read from the schemas contracts embeds.
// A given file with the $id of an embedded one is used in its place, for this call only.
// A document the schema refuses gives an *Invalid; each call compiles anew, so many goroutines may call it at once.
func ValidateIn(root string, files map[string]json.RawMessage, doc []byte) error {
	c := newCompiler()
	parsed := make(map[string]any, len(files))
	for id, text := range files {
		if u, err := url.Parse(id); err != nil || !u.IsAbs() || u.Fragment != "" {
			return fmt.Errorf("schema %s: the key is not an absolute $id", id)
		}
		value, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
		if err != nil {
			return fmt.Errorf("schema %s: %w", id, err)
		}
		if own, _ := value.(map[string]any)["$id"].(string); own != "" && own != id {
			if _, given := files[own]; !given {
				return fmt.Errorf("schema %s: a key is the file's own $id, %s, or an alias given next to it", id, own)
			}
		}
		if err := c.AddResource(id, value); err != nil {
			return fmt.Errorf("schema %s: %w", id, err)
		}
		parsed[id] = value
	}
	s, err := c.Compile(root)
	if err != nil {
		return fmt.Errorf("%s: %w", root, err)
	}
	return validated(s, doc, func(base string) any {
		if doc, ok := parsed[base]; ok {
			return doc
		}
		doc, _ := loader.Load(base)
		return doc
	})
}

// validated checks doc, JSON text, against s; docOf is as invalidOf takes it.
func validated(s *jsonschema.Schema, doc []byte, docOf func(base string) any) error {
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		return fmt.Errorf("the document is not JSON: %w", err)
	}
	return invalidOf(s.Validate(value), docOf)
}

// invalidOf turns the validator's error into an *Invalid; any other error, or nil, passes through. docOf is the parsed schema file at an address, nil when unknown; a failure's words come from its titles.
func invalidOf(err error, docOf func(base string) any) error {
	var cause *jsonschema.ValidationError
	if !errors.As(err, &cause) {
		return err
	}
	return &Invalid{Failures: reported(failures(cause, nil, nil, docOf)), cause: cause}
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

// failures appends each leaf of e's tree: the leaves say what failed, the inner nodes only group them. A leaf of extra properties gives one failure per key, at that key, so a caller places each by data alone. above is e's ancestors, outermost first.
func failures(e *jsonschema.ValidationError, found []Failure, above []*jsonschema.ValidationError, docOf func(base string) any) []Failure {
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
		return append(found, Failure{Location: pointerOf(e.InstanceLocation), Keyword: keyword, Message: messageOf(e, above, docOf)})
	}
	causes, wanted := branches(e)
	if wanted != nil {
		return append(found, Failure{Location: pointerOf(e.InstanceLocation), Keyword: "type", Message: englishText.Sprintf("got %s, want %s", wanted.Got, listed(wanted.Want))})
	}
	for _, c := range causes {
		found = failures(c, found, append(slices.Clip(above), e), docOf)
	}
	return found
}

// mostChoices is the most choices a refused value's message lists; past it the list is too long to read.
const mostChoices = 8

// longestValue is the most runes of a value a message shows; a longer one is cut, so one value cannot flood a line.
const longestValue = 60

// messageOf says what is wrong at leaf e. A value a pattern, enum or const refuses is named by what it should be, as a pattern means nothing to a person: by the schema's noun, "'thik' is not a border width (thin, normal, thick)", else by its place, "'thik' is not allowed for border-width"; any other failure keeps the validator's words.
func messageOf(e *jsonschema.ValidationError, above []*jsonschema.ValidationError, docOf func(base string) any) string {
	var got any
	var choices []any
	switch k := e.ErrorKind.(type) {
	case *kind.Pattern:
		got = k.Got
	case *kind.Enum:
		got, choices = k.Got, k.Want
	case *kind.Const:
		got, choices = k.Got, []any{k.Want}
	default:
		return e.ErrorKind.LocalizedString(englishText)
	}
	chain := append(slices.Clip(above), e)
	noun, named := nounOf(chain, docOf)
	key := keyOf(chain, e.InstanceLocation)
	if words := keyWords(key); !named && (noun == words || strings.HasSuffix(noun, " "+words)) {
		// a $defs entry named after its property says the key again, which may be no noun ("a when", "a rule when")
		noun = ""
	}
	text := shown(got) + " is not allowed here"
	if noun != "" {
		article := "a "
		if strings.ContainsAny(noun[:1], "aeiou") {
			article = "an "
		}
		text = shown(got) + " is not " + article + noun
	} else if key != "" {
		text = shown(got) + " is not allowed for " + key
	}
	if len(choices) > 0 && len(choices) <= mostChoices {
		words := make([]string, len(choices))
		for i, c := range choices {
			words[i] = shown(c)
		}
		text += " (" + strings.Join(words, ", ") + ")"
	}
	return text
}

// nounOf names what the value at the end of chain should be, from its schema alone: the title of the nearest schema checking that value (titled true), else the name of the $defs entry it was checked by, in words; "" when the schema names nothing. A key is never a noun: a key the user writes, or a verb or a plural, does not say what a value is.
func nounOf(chain []*jsonschema.ValidationError, docOf func(base string) any) (noun string, titled bool) {
	leaf := chain[len(chain)-1]
	for _, n := range slices.Backward(chain) {
		if !slices.Equal(n.InstanceLocation, leaf.InstanceLocation) {
			break
		}
		urls := []string{n.SchemaURL}
		if ref, ok := n.ErrorKind.(*kind.Reference); ok {
			// the target is checked inside the reference, so it is the nearer schema
			urls = []string{ref.URL, n.SchemaURL}
		}
		for _, u := range urls {
			// a document's own title names the document, not a value in it
			if len(leaf.InstanceLocation) > 0 || len(fragmentOf(u)) > 0 {
				if title := titleAt(u, docOf); title != "" {
					return strings.ToLower(title), true
				}
			}
			if tokens := fragmentOf(u); len(tokens) >= 2 && slices.Contains([]string{"$defs", "definitions"}, tokens[len(tokens)-2]) {
				return keyWords(tokens[len(tokens)-1]), false
			}
		}
	}
	return "", false
}

// keyOf is the property name, as written, of the value at at, or of the list holding it for a list item; "" for a key the user chose (a map entry), for the whole document, or where the schema does not say. It is read from the schemas that checked the value, so a number written as a map key is not taken for a list index.
func keyOf(chain []*jsonschema.ValidationError, at []string) string {
	item := false
	for _, n := range chain {
		if !slices.Equal(n.InstanceLocation, at) {
			continue
		}
		tokens, place := fragmentOf(n.SchemaURL), at
		for len(place) > 0 {
			last := len(tokens) - 1
			switch {
			case last >= 1 && tokens[last-1] == "properties" && tokens[last] == place[len(place)-1]:
				return place[len(place)-1]
			case last >= 0 && tokens[last] == "items":
				tokens, place, item = tokens[:last], place[:len(place)-1], true
			case last >= 1 && tokens[last-1] == "prefixItems":
				tokens, place, item = tokens[:last-1], place[:len(place)-1], true
			default:
				place = nil
			}
		}
	}
	if item {
		// the list itself may have been reached by a $ref, whose node sits at the list's own place
		return keyOf(chain, at[:len(at)-1])
	}
	return ""
}

// fragmentOf is the JSON pointer tokens of a schema URL's fragment, unescaped; none for a file's root.
func fragmentOf(schemaURL string) []string {
	_, fragment, _ := strings.Cut(schemaURL, "#")
	if fragment == "" || fragment == "/" {
		return nil
	}
	tokens := strings.Split(strings.TrimPrefix(fragment, "/"), "/")
	for i, t := range tokens {
		if unescaped, err := url.PathUnescape(t); err == nil {
			t = unescaped
		}
		tokens[i] = jsonptr.Unescape(t)
	}
	return tokens
}

// titleAt is the title of the schema at schemaURL, read from its file; "" when it has none or the file is unknown.
func titleAt(schemaURL string, docOf func(base string) any) string {
	base, _, _ := strings.Cut(schemaURL, "#")
	v := docOf(base)
	for _, t := range fragmentOf(schemaURL) {
		switch node := v.(type) {
		case map[string]any:
			v = node[t]
		case []any:
			i, err := strconv.Atoi(t)
			if err != nil || i < 0 || i >= len(node) {
				return ""
			}
			v = node[i]
		default:
			return ""
		}
	}
	schema, _ := v.(map[string]any)
	title, _ := schema["title"].(string)
	return title
}

// keyWords writes a name as lower-case words: "color-name", "color_name" and "colorName" are all "color name".
func keyWords(key string) string {
	var b strings.Builder
	var last rune
	for _, r := range key {
		switch {
		case r == '-' || r == '_':
			b.WriteRune(' ')
		case unicode.IsUpper(r):
			if unicode.IsLower(last) || unicode.IsDigit(last) {
				b.WriteRune(' ')
			}
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteRune(r)
		}
		last = r
	}
	return b.String()
}

// shown is a value as a message writes it: a string quoted the way the validator quotes, with control characters escaped; anything else as bare JSON, which escapes its own control characters, so 2 and null are told from '2' and 'null'. A long value is cut.
func shown(v any) string {
	text, isString := v.(string)
	if !isString {
		raw, err := json.Marshal(v)
		if err != nil {
			raw = []byte(fmt.Sprint(v))
		}
		text = string(raw)
	}
	if runes := []rune(text); len(runes) > longestValue {
		text = string(runes[:longestValue]) + "…"
	}
	if !isString {
		return text
	}
	quoted := strconv.Quote(text)
	quoted = strings.ReplaceAll(quoted[1:len(quoted)-1], `\"`, `"`)
	return "'" + strings.ReplaceAll(quoted, "'", `\'`) + "'"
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
func pointerOf(tokens []string) string { return jsonptr.Of(tokens...) }

// schemaAt is the compiled schema at p, compiled the first time it is asked for with what it refers to, so a call pays only for the schemas it uses.
func schemaAt(p string) (*jsonschema.Schema, error) {
	compileMu.RLock()
	s, ok := compiled[p]
	compileMu.RUnlock()
	if ok {
		return s, nil
	}
	_, _, root, err := address(p)
	if err != nil {
		return nil, err
	}
	compileMu.Lock()
	defer compileMu.Unlock()
	if s, ok := compiled[p]; ok {
		return s, nil
	}
	s, err = compiler().Compile(root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	compiled[p] = s
	return s, nil
}

// compiler is Validate's one compiler, so a schema shared by many is compiled once; it reads a file through loader only when a schema needs it.
var compiler = sync.OnceValue(newCompiler)

// newCompiler compiles as Validate does: draft 2020-12 unless a schema says, formats asserted, and a schema it was not given read from contracts.
func newCompiler() *jsonschema.Compiler {
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	c.UseLoader(loader)
	return c
}

// indexedSchema is one schema file of FS: its path, its $id, its text and that text parsed, the first time it is needed.
type indexedSchema struct {
	path, id string
	text     []byte
	doc      func() (any, error)
}

// schemaIndex is every schema file of FS by its path and by its $id.
type schemaIndex struct {
	byPath, byID map[string]*indexedSchema
}

// index reads every schema file's $id once, not its whole text, so a first call does not parse every schema; Validate's compiler and Closure both look schemas up in it.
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
		id, err := idOf(text)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if other, ok := idx.byID[id]; ok {
			return fmt.Errorf("%s: $id %s is also %s's", p, id, other.path)
		}
		f := &indexedSchema{path: p, id: id, text: text, doc: sync.OnceValues(func() (any, error) {
			doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", p, err)
			}
			return doc, nil
		})}
		idx.byPath[p], idx.byID[id] = f, f
		return nil
	})
	return idx, err
})

// idOf is the top-level $id of a schema file's text, read without parsing the rest of the file once it is found.
func idOf(text []byte) (string, error) {
	d := json.NewDecoder(bytes.NewReader(text))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return "", errors.New("not a JSON object")
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return "", err
		}
		if key == "$id" {
			var id string
			if err := d.Decode(&id); err != nil || id == "" {
				return "", errors.New("no $id")
			}
			return id, nil
		}
		var skipped json.RawMessage
		if err := d.Decode(&skipped); err != nil {
			return "", err
		}
	}
	return "", errors.New("no $id")
}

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
