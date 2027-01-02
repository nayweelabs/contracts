package contracts_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A designer/v8 elementStyle's parts are keyed by the parts its style draws (defs elementStyle parts), a check the schema cannot make, so every v8 sample and good case is held to it, and v9's and v10alpha1's, which take v8's elementStyle.
func TestV8StylePartsAreDrawnParts(t *testing.T) {
	for _, v := range []string{"v8", "v9", "v10alpha1"} {
		t.Run(v, func(t *testing.T) { stylePartsAreDrawnParts(t, v) })
	}
}

func stylePartsAreDrawnParts(t *testing.T, v string) {
	files, _ := filepath.Glob("designer/" + v + "/samples/*.json")
	good, _ := filepath.Glob("testdata/good/designer/" + v + "/*/*.json")
	files = append(files, good...)
	seen := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var doc any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		walkJSON(doc, func(o map[string]any) {
			parts, ok := o["parts"].(map[string]any)
			style, isStyle := o["style"].(map[string]any)
			if !ok || !isStyle {
				return
			}
			seen++
			for name := range parts {
				if _, drawn := style[name]; !drawn {
					t.Errorf("%s: parts names %q, which its style does not draw", f, name)
				}
			}
		})
	}
	if seen == 0 {
		t.Fatalf("no %s sample or good case gives an elementStyle parts", v)
	}
}

// The fields a Look's spec and an Animation's spec have beside the look properties both take from designer/v8 defs styleParts.
var (
	v8LookOnly      = []string{"base", "description"}
	v8AnimationOnly = []string{"base", "description", "motion", "speed", "strength", "repeat"}
)

// A designer/v8 Animation's spec takes the look properties from the one list a Look's spec takes (defs styleParts, D671), so the two lists cannot drift: their own fields aside, both reach the same properties. designer/v9 and v10alpha1 take v8's look and animation files, so they are held to the same.
func TestV8AnimationTakesTheLookProperties(t *testing.T) {
	for _, v := range []string{"v8", "v9", "v10alpha1"} {
		t.Run(v, func(t *testing.T) { animationTakesTheLookProperties(t, v) })
	}
}

func animationTakesTheLookProperties(t *testing.T, v string) {
	read := func() map[string]any {
		return map[string]any{
			"defs.schema.json":           readJSON(t, "designer/"+v+"/defs.schema.json"),
			"animation-file.schema.json": readJSON(t, "designer/"+v+"/animation-file.schema.json"),
		}
	}
	if drift := v8LookPropertyDrift(t, read()); drift != "" {
		t.Error(drift)
	}
	// A property a look gains alone is drift, so the check is shown to catch it.
	docs := read()
	lookParts := asMap(asMap(docs["defs.schema.json"].(map[string]any)["$defs"])["lookParts"])
	lookParts["properties"] = map[string]any{"glitter": map[string]any{"type": "boolean"}}
	if v8LookPropertyDrift(t, docs) == "" {
		t.Error("a property added to a look's parts alone was not caught")
	}
	// An animation that declares a look property again, with a type of its own, shadows the one list, so that is drift too.
	docs = read()
	spec := asMap(asMap(docs["animation-file.schema.json"].(map[string]any)["properties"])["spec"])
	asMap(spec["properties"])["border-color"] = map[string]any{"type": "boolean"}
	if v8LookPropertyDrift(t, docs) == "" {
		t.Error("a look property declared again in an animation's spec was not caught")
	}
}

// v8LookPropertyDrift says how the look properties a Look's spec and an Animation's spec reach differ, or "" when they are the same.
func v8LookPropertyDrift(t *testing.T, docs map[string]any) string {
	t.Helper()
	look := v8PropertiesOf(t, docs, "defs.schema.json", "#/$defs/lookParts", map[string]bool{})
	animation := v8PropertiesOf(t, docs, "animation-file.schema.json", "#/properties/spec", map[string]bool{})
	shared := v8PropertiesOf(t, docs, "defs.schema.json", "#/$defs/styleParts", map[string]bool{})
	spec, _ := lookup(docs["animation-file.schema.json"], "#/properties/spec")
	var shadowed []string
	for name := range asMap(asMap(spec)["properties"]) {
		if shared[name] {
			shadowed = append(shadowed, name)
		}
	}
	if len(shadowed) > 0 {
		slices.Sort(shadowed)
		return "an animation's spec declares look properties again, beside the one list (defs styleParts): " + strings.Join(shadowed, ", ")
	}
	if !look["fill"] {
		t.Fatalf("a look's parts reach no fill: %v", slices.Sorted(maps.Keys(look)))
	}
	for _, f := range v8LookOnly {
		delete(look, f)
	}
	for _, f := range v8AnimationOnly {
		delete(animation, f)
	}
	if maps.Equal(look, animation) {
		return ""
	}
	return "a look's parts reach " + strings.Join(slices.Sorted(maps.Keys(look)), ", ") + "; an animation's spec reaches " + strings.Join(slices.Sorted(maps.Keys(animation)), ", ")
}

// v8PropertiesOf is every property name the schema at ref in file declares, its own and those of each $ref and allOf entry it holds with, followed into the other file of the same designer version.
func v8PropertiesOf(t *testing.T, docs map[string]any, file, ref string, seen map[string]bool) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	if seen[file+ref] {
		return names
	}
	seen[file+ref] = true
	node, ok := lookup(docs[file], ref)
	if !ok {
		t.Fatalf("%s%s is not there", file, ref)
	}
	schema := asMap(node)
	for name := range asMap(schema["properties"]) {
		names[name] = true
	}
	var refs []string
	if r, ok := schema["$ref"].(string); ok {
		refs = append(refs, r)
	}
	for _, entry := range asList(schema["allOf"]) {
		if r, ok := asMap(entry)["$ref"].(string); ok {
			refs = append(refs, r)
		}
	}
	for _, r := range refs {
		target, pointer, _ := strings.Cut(r, "#")
		if target == "" {
			target = file
		}
		maps.Copy(names, v8PropertiesOf(t, docs, target, "#"+pointer, seen))
	}
	return names
}

// walkJSON calls visit on every object in v, v itself included.
func walkJSON(v any, visit func(map[string]any)) {
	switch x := v.(type) {
	case map[string]any:
		visit(x)
		for _, c := range x {
			walkJSON(c, visit)
		}
	case []any:
		for _, c := range x {
			walkJSON(c, visit)
		}
	}
}
