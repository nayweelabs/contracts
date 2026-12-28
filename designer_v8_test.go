package contracts_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A designer/v8 elementStyle's parts are keyed by the parts its style draws (defs elementStyle parts), a check the schema cannot make, so every v8 sample and good case is held to it.
func TestV8StylePartsAreDrawnParts(t *testing.T) {
	files, _ := filepath.Glob("designer/v8/samples/*.json")
	good, _ := filepath.Glob("testdata/good/designer/v8/*/*.json")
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
		t.Fatal("no v8 sample or good case gives an elementStyle parts")
	}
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
