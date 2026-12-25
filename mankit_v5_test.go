package contracts_test

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const mankitV5AppConfig = "mankit/v5/app-config.schema.json"

// prefixPattern is the not-pattern beside a key-list enum, such as ^notify(\.|$): the keys it names start with its word and a dot.
var prefixPattern = regexp.MustCompile(`^\^([a-z][a-z0-9_-]*)\(\\\.\|\$\)$`)

// Each propertyNames enum in mankit/v5 $defs.spec, or in one of its allOf entries, lists exactly the keys of spec's properties that start with the word of its not-pattern, so the two lists cannot drift.
func TestMankitV5SpecKeyListsMatchItsProperties(t *testing.T) {
	spec := readJSON(t, mankitV5AppConfig).(map[string]any)["$defs"].(map[string]any)["spec"].(map[string]any)
	parts := []map[string]any{spec}
	for _, entry := range asList(spec["allOf"]) {
		if m, ok := entry.(map[string]any); ok {
			parts = append(parts, m)
		}
	}
	var properties []string
	for _, part := range parts {
		for name := range asMap(part["properties"]) {
			properties = append(properties, name)
		}
	}
	// Each of these key groups is closed by its own propertyNames enum; one dropped whole must fail here too.
	closed := map[string]bool{"notify.": false, "retention.": false}
	found := 0
	// JSON Schema cannot $ref a patternProperties key, so each pattern a propertyNames branch takes must be a patternProperties key too.
	var patterns, taken []string
	for _, part := range parts {
		for p := range asMap(part["patternProperties"]) {
			patterns = append(patterns, p)
		}
		var prefix string
		var enum []string
		for _, branch := range asList(asMap(part["propertyNames"])["anyOf"]) {
			b := asMap(branch)
			if p, ok := b["pattern"].(string); ok {
				taken = append(taken, p)
			}
			if p, ok := asMap(b["not"])["pattern"].(string); ok {
				if m := prefixPattern.FindStringSubmatch(p); m != nil {
					prefix = m[1] + "."
				}
			}
			for _, v := range asList(b["enum"]) {
				enum = append(enum, v.(string))
			}
		}
		if enum == nil {
			continue
		}
		if prefix == "" {
			t.Fatalf("a propertyNames enum %v has no not-pattern ^<word>(\\.|$) beside it", enum)
		}
		found++
		closed[prefix] = true
		var want []string
		for _, name := range properties {
			if strings.HasPrefix(name, prefix) {
				want = append(want, name)
			}
		}
		slices.Sort(want)
		slices.Sort(enum)
		if !slices.Equal(enum, want) {
			t.Errorf("the %s* enum is %v, but properties name %v", prefix, enum, want)
		}
	}
	if found == 0 {
		t.Fatal("no propertyNames enum in $defs.spec")
	}
	slices.Sort(patterns)
	slices.Sort(taken)
	if !slices.Equal(patterns, taken) {
		t.Errorf("propertyNames takes the patterns %v, but patternProperties names %v", taken, patterns)
	}
	for prefix, ok := range closed {
		if !ok {
			t.Errorf("the %s* keys have no propertyNames enum in $defs.spec", prefix)
		}
	}
}

// An app schema that closes spec the repo's way, unevaluatedProperties false over mankit/v5 $defs.spec, still refuses a typo in any key.
func TestAnAppClosesMankitV5Spec(t *testing.T) {
	const appID = "https://schemas.naywee.com/garden/v1/app-config.schema.json"
	app, err := jsonschema.UnmarshalJSON(strings.NewReader(`{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "` + appID + `",
  "allOf": [{"$ref": "https://schemas.naywee.com/mankit/v5/app-config.schema.json"}],
  "properties": {
    "spec": {
      "allOf": [{"$ref": "https://schemas.naywee.com/mankit/v5/app-config.schema.json#/$defs/spec"}],
      "properties": {"beds": {"type": ["integer", "null"]}},
      "unevaluatedProperties": false
    }
  }
}`))
	if err != nil {
		t.Fatal(err)
	}
	c := compiler(t)
	if err := c.AddResource(appID, app); err != nil {
		t.Fatal(err)
	}
	schema, err := c.Compile(appID)
	if err != nil {
		t.Fatal(err)
	}
	config := func(spec string) any {
		doc, err := jsonschema.UnmarshalJSON(strings.NewReader(`{"apiVersion": "naywee/garden/config/v1", "kind": "Config", "metadata": {"id": "garden"}, "spec": ` + spec + `}`))
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	if err := schema.Validate(config(`{"beds": 3, "queue.wait": "10s", "notify.toast.time": "10s", "notify.as.ping.show": "toast", "retention.logs.days": 7}`)); err != nil {
		t.Errorf("a good config is refused: %v", err)
	}
	const mankitSpec = "https://schemas.naywee.com/mankit/v5/app-config.schema.json#/$defs/spec"
	mankitOnly, err := c.Compile(mankitSpec)
	if err != nil {
		t.Fatal(err)
	}
	closure := appID + "#/properties/spec/unevaluatedProperties"
	// Each bad case names the keyword location that must refuse it. A key mankit refuses is also unevaluated, so the app's closure refuses it too; a closure case is therefore one mankit/v5 $defs.spec alone takes.
	for name, bad := range map[string]struct{ spec, at string }{
		"a typo of the app's key":    {`{"bedz": 3}`, closure},
		"a typo of a mankit key":     {`{"queue.wat": "10s"}`, closure},
		"a typo of a notify key":     {`{"notify.toast.tiem": "10s"}`, mankitSpec + "/propertyNames"},
		"fallback as a meaning word": {`{"notify.as.fallback.show": "toast"}`, mankitSpec + "/propertyNames"},
		// mankit/v5's own retention rule alone is also proved by testdata/bad/mankit/v5/app-config/a-typo-in-a-retention-key.json
		"a typo of a retention key": {`{"retention.logs.dayz": 7}`, mankitSpec + "/allOf/1/propertyNames"},
	} {
		var refused *jsonschema.ValidationError
		if err := schema.Validate(config(bad.spec)); !errors.As(err, &refused) {
			t.Errorf("%s is taken: %s", name, bad.spec)
		} else if !refusedAt(refused, bad.at) {
			t.Errorf("%s is refused, but not at %s: %v", name, bad.at, err)
		}
		if bad.at == closure {
			doc, err := jsonschema.UnmarshalJSON(strings.NewReader(bad.spec))
			if err != nil {
				t.Fatal(err)
			}
			if err := mankitOnly.Validate(doc); err != nil {
				t.Errorf("%s is meant for the app's closure, but mankit/v5 $defs.spec refuses it: %v", name, err)
			}
		}
	}
}

// refusedAt reports whether e or one of its causes is a refusal at the keyword location at.
func refusedAt(e *jsonschema.ValidationError, at string) bool {
	if e.SchemaURL == at {
		return true
	}
	for _, c := range e.Causes {
		if refusedAt(c, at) {
			return true
		}
	}
	return false
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}
