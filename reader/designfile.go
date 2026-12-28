package reader

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"sync"

	"go.naywee.com/contracts/v2"
)

// The design forms the design-file step moves between (apiversion/v2/forms.yaml): design/v5, which designer/app/v6 and v7 read, and design/v6, which designer/app/v8 reads.
const (
	designFormV5 = "naywee/designer/design/v5"
	designFormV6 = "naywee/designer/design/v6"
)

// designFileOf is the schema of each design file kind with one of its own, at design/v5 (designer/v6 and v7) and at design/v6 (designer/v8); every other kind is a resource, defs document.
var designFileOf = map[string][2]string{
	"Design":      {"designer/v6/design-file.schema.json", "designer/v8/design-file.schema.json"},
	"Definitions": {"designer/v6/definitions-file.schema.json", "designer/v8/definitions-file.schema.json"},
	"Markers":     {"designer/v6/markers-file.schema.json", "designer/v8/markers-file.schema.json"},
	"Look":        {"designer/v7/look-file.schema.json", "designer/v8/look-file.schema.json"},
	"Animation":   {"designer/v7/animation-file.schema.json", "designer/v8/animation-file.schema.json"},
}

// DesignFileSchemas is the schema a file of kind meets at design/v5, which UpgradeDesignFileV6Folded reads, and at design/v6, which it gives.
func DesignFileSchemas(kind string) (from, to string) {
	if s, ok := designFileOf[kind]; ok {
		return s[0], s[1]
	}
	return "designer/v6/defs.schema.json#/$defs/document", "designer/v8/defs.schema.json#/$defs/document"
}

// UpgradeDesignFileV6Folded is the step for one file of a design from design/v5 to design/v6 (CT-RULE-3, Q6 A): every file takes design/v6, and a Link file whose spec gives no type, or one that is neither about nor flow, gets a type written out, as v8 reads an untyped Link at a finding as about (link-type-by-ends) where v7 read its label.
// It follows D504: the type is the one its label gave in designer/app/v7, and about when the label gives neither; a label in both is refused, as Designer's check refuses it.
// annotates and traverses are the design's features.edges readings, by label as written or already folded: the step folds their keys and each Link's label with LabelKey itself, into maps of its own, so the caller's maps stay as they are.
func UpgradeDesignFileV6Folded(annotates, traverses map[string]bool) Step {
	return UpgradeDesignFileV6Noted(annotates, traverses, nil)
}

// UpgradeDesignFileV6Noted is UpgradeDesignFileV6Folded that also says, through note, each value the step drops: a word in design.yml's spec.board.ui.inspector that is no inspector section design/v6 has (D659), such as description, which Designer v11.1.0+ wrote and released Designers read as the problem inspector_section_unknown and drew without.
// note is called once per dropped word, with its kind and, for tabs, its tab; a nil note says nothing.
func UpgradeDesignFileV6Noted(annotates, traverses map[string]bool, note func(string)) Step {
	return upgradeDesignFileV6(LabelKey, foldKeys(annotates), foldKeys(traverses), true, note)
}

// foldKeys is m with each key folded by LabelKey, in a new map; a label is true when any of its spellings is.
func foldKeys(m map[string]bool) map[string]bool {
	folded := make(map[string]bool, len(m))
	for k, v := range m {
		folded[LabelKey(k)] = folded[LabelKey(k)] || v
	}
	return folded
}

// UpgradeDesignFileV6 is the step for one file of a design from design/v5 to design/v6 (CT-RULE-3, Q6 A): every file takes design/v6, and a Link file whose spec gives no type, or one that is neither about nor flow, gets the type its label gave in designer/app/v7, written out, as v8 reads an untyped Link at a finding as about (link-type-by-ends) where v7 read its label.
// labelKey folds a label as Designer compares labels, and annotates and traverses are the design's features.edges readings, keyed the same way.
// A label that gives neither leaves the Link as it is, which is not D504's rule (migrate writes about then); a label in both is refused, as Designer's check refuses it.
//
// Deprecated: use UpgradeDesignFileV6Folded, which folds labels with LabelKey itself and follows D504.
func UpgradeDesignFileV6(labelKey func(string) string, annotates, traverses map[string]bool) Step {
	return upgradeDesignFileV6(labelKey, annotates, traverses, false, nil)
}

// upgradeDesignFileV6 is both design-file steps; aboutForNeither writes about on a Link whose label gives neither type (D504), and note, when not nil, hears each value the step drops.
func upgradeDesignFileV6(labelKey func(string) string, annotates, traverses map[string]bool, aboutForNeither bool, note func(string)) Step {
	return func(v5 []byte) ([]byte, error) {
		var doc map[string]any
		if err := decodeAsWritten(v5, &doc); err != nil {
			return nil, err
		}
		if doc["apiVersion"] != designFormV5 {
			return nil, fmt.Errorf("not a design/v5 file: apiVersion is %q", doc["apiVersion"])
		}
		kind, _ := doc["kind"].(string)
		from, to := DesignFileSchemas(kind)
		checked := v5
		if kind == "Design" {
			dropped, err := dropUnknownInspectorWords(doc, note)
			if err != nil {
				return nil, err
			}
			if dropped {
				if checked, err = json.Marshal(doc); err != nil {
					return nil, err
				}
			}
		}
		if err := contracts.Validate(from, checked); err != nil {
			return nil, fmt.Errorf("not a design/v5 %s file: %w", kind, err)
		}
		doc["apiVersion"] = designFormV6
		if spec, ok := doc["spec"].(map[string]any); ok && kind == "Link" {
			written, _ := spec["type"].(string)
			label, _ := spec["label"].(string)
			if t := LinkTypeOf(written, labelKey(label), false, annotates, traverses); t.Type == "" {
				switch {
				case t.About() && t.Flow():
					return nil, fmt.Errorf("the Link %v: its label %q is in both features.edges annotates and traverses", doc["id"], label)
				case t.About():
					spec["type"] = LinkAbout
				case t.Flow():
					spec["type"] = LinkFlow
				case aboutForNeither:
					spec["type"] = LinkAbout
				}
			}
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(doc); err != nil {
			return nil, err
		}
		if err := contracts.Validate(to, buf.Bytes()); err != nil {
			return nil, fmt.Errorf("the step does not give a design/v6 %s file: %w", kind, err)
		}
		return buf.Bytes(), nil
	}
}

// inspectorTabs are the tabs a kind's inspector sections may be given in (designer/v8 design-file.schema.json spec.board.ui.inspector).
var inspectorTabs = []string{"fields", "links", "flows", "drawn"}

// dropUnknownInspectorWords takes out of the Design file doc each word in spec.board.ui.inspector, a kind's list or one of its tabs, that design/v6's inspectorSection enum does not have, and tells note each one, with its kind and tab.
// Neither design/v5 nor design/v6 allows such a word, yet Designer v11.1.0+ wrote one (description) and released Designers drew the inspector without it (inspector_section_unknown), so the step drops it, as they did, before it checks the file against design/v5 (D659).
// Only text is dropped: anything else in a list is kept, so design/v5 refuses it as before. It says whether it dropped any word.
func dropUnknownInspectorWords(doc map[string]any, note func(string)) (bool, error) {
	spec, _ := doc["spec"].(map[string]any)
	board, _ := spec["board"].(map[string]any)
	ui, _ := board["ui"].(map[string]any)
	inspector, _ := ui["inspector"].(map[string]any)
	if len(inspector) == 0 {
		return false, nil
	}
	known, err := inspectorSections()
	if err != nil {
		return false, err
	}
	dropped := false
	keep := func(kind, tab string, list []any) []any {
		kept := list[:0:0]
		for _, item := range list {
			if word, ok := item.(string); ok && !slices.Contains(known, word) {
				dropped = true
				if note != nil {
					where := "spec.board.ui.inspector." + kind
					if tab != "" {
						where += "." + tab
					}
					note(fmt.Sprintf("%s: dropped %q, no inspector section in design/v6", where, word))
				}
				continue
			}
			kept = append(kept, item)
		}
		return kept
	}
	kinds := make([]string, 0, len(inspector))
	for kind := range inspector {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	for _, kind := range kinds {
		switch sections := inspector[kind].(type) {
		case []any:
			inspector[kind] = keep(kind, "", sections)
		case map[string]any:
			for _, tab := range inspectorTabs {
				if list, ok := sections[tab].([]any); ok {
					sections[tab] = keep(kind, tab, list)
				}
			}
		}
	}
	return dropped, nil
}

// inspectorSections is design/v6's inspectorSection enum (designer/v8 defs.schema.json), read from the schema so the list is kept in one place.
var inspectorSections = sync.OnceValues(func() ([]string, error) {
	const at = "designer/v8/defs.schema.json"
	text, err := contracts.FS.ReadFile(at)
	if err != nil {
		return nil, err
	}
	var schema struct {
		Defs struct {
			InspectorSection struct {
				Enum []string `json:"enum"`
			} `json:"inspectorSection"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(text, &schema); err != nil {
		return nil, err
	}
	if len(schema.Defs.InspectorSection.Enum) == 0 {
		return nil, fmt.Errorf("%s gives no $defs.inspectorSection enum", at)
	}
	return schema.Defs.InspectorSection.Enum, nil
})

// decodeAsWritten decodes one JSON value with its numbers as written.
func decodeAsWritten(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("invalid character after top-level value")
	}
	return nil
}
