package reader

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"sync"

	"go.naywee.com/contracts/v2"
)

// The design forms the design-file steps move between (apiversion/v2/forms.yaml): design/v5, which designer/app/v6 and v7 read, design/v6, which designer/app/v8 reads, and design/v7, which designer/app/v9 reads.
const (
	designFormV5 = "naywee/designer/design/v5"
	designFormV6 = "naywee/designer/design/v6"
	designFormV7 = "naywee/designer/design/v7"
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
// It drops each word in design.yml's spec.board.ui.inspector that is no inspector section design/v6 has (D659); UpgradeDesignFileV6Noted says which.
// It moves an inline pulse, in a rule's then.looks or a thing's ui-design.styles, onto animation pulse (D743).
func UpgradeDesignFileV6Folded(annotates, traverses map[string]bool) Step {
	return withoutNotes(UpgradeDesignFileV6Noted(annotates, traverses))
}

// UpgradeDesignFileV6Noted is UpgradeDesignFileV6Folded that also gives its notes, one for each value it drops, sorted: a word in design.yml's spec.board.ui.inspector that is no inspector section design/v6 has (D659), such as description, which Designer v11.1.0+ wrote and released Designers read as the problem inspector_section_unknown and drew without.
// A note reads spec.board.ui.inspector.<kind>[.<tab>]: dropped "<word>".
func UpgradeDesignFileV6Noted(annotates, traverses map[string]bool) func([]byte) ([]byte, []string, error) {
	return upgradeDesignFileV6(LabelKey, foldKeys(annotates), foldKeys(traverses), true)
}

// withoutNotes is step as a Step, its notes left out.
func withoutNotes(step func([]byte) ([]byte, []string, error)) Step {
	return func(older []byte) ([]byte, error) {
		newer, _, err := step(older)
		return newer, err
	}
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
	return withoutNotes(upgradeDesignFileV6(labelKey, annotates, traverses, false))
}

// upgradeDesignFileV6 is both design-file steps, with the notes of what it drops; aboutForNeither writes about on a Link whose label gives neither type (D504).
func upgradeDesignFileV6(labelKey func(string) string, annotates, traverses map[string]bool, aboutForNeither bool) func([]byte) ([]byte, []string, error) {
	return func(v5 []byte) ([]byte, []string, error) {
		var doc map[string]any
		if err := decodeAsWritten(v5, &doc); err != nil {
			return nil, nil, err
		}
		if doc["apiVersion"] != designFormV5 {
			return nil, nil, fmt.Errorf("not a design/v5 file: apiVersion is %q", doc["apiVersion"])
		}
		kind, _ := doc["kind"].(string)
		from, to := DesignFileSchemas(kind)
		checked := v5
		var notes []string
		switch kind {
		case "Definitions":
			var err error
			if checked, err = withoutBuiltinAmendments(v5, doc); err != nil {
				return nil, nil, err
			}
		case "Design":
			var err error
			if notes, err = dropUnknownInspectorWords(doc); err != nil {
				return nil, nil, err
			}
			if len(notes) > 0 {
				if checked, err = json.Marshal(doc); err != nil {
					return nil, nil, err
				}
			}
		}
		if err := contracts.Validate(from, checked); err != nil {
			return nil, nil, fmt.Errorf("not a design/v5 %s file: %w", kind, err)
		}
		doc["apiVersion"] = designFormV6
		movePulse(kind, doc)
		if spec, ok := doc["spec"].(map[string]any); ok && kind == "Link" {
			written, _ := spec["type"].(string)
			label, _ := spec["label"].(string)
			if t := LinkTypeOf(written, labelKey(label), false, annotates, traverses); t.Type == "" {
				switch {
				case t.About() && t.Flow():
					return nil, nil, fmt.Errorf("the Link %v: its label %q is in both features.edges annotates and traverses", doc["id"], label)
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
			return nil, nil, err
		}
		if err := contracts.Validate(to, buf.Bytes()); err != nil {
			return nil, nil, fmt.Errorf("the step does not give a design/v6 %s file: %w", kind, err)
		}
		return buf.Bytes(), notes, nil
	}
}

// movePulse moves a design/v5 file's inline pulse onto the animation design/v6 names (D743, D671): a Definitions file's rule whose then.looks holds an inline style with pulse true gets then.animation pulse, and a thing whose ui-design.styles holds one gets ui-design.animation pulse; an animation already named is kept.
// The pulse key goes from each inline style, true or false; a style left with no property stays, as {}.
func movePulse(kind string, doc map[string]any) {
	spec, _ := doc["spec"].(map[string]any)
	// dropPulse removes pulse from each inline style in looks, a string, a style or a list of both, and tells whether one said true.
	dropPulse := func(looks any) bool {
		items, ok := looks.([]any)
		if !ok {
			items = []any{looks}
		}
		pulsed := false
		for _, item := range items {
			if style, ok := item.(map[string]any); ok {
				if on, _ := style["pulse"].(bool); on {
					pulsed = true
				}
				delete(style, "pulse")
			}
		}
		return pulsed
	}
	// animate names the animation pulse on holder when it names none.
	animate := func(holder map[string]any) {
		if _, named := holder["animation"]; !named {
			holder["animation"] = "pulse"
		}
	}
	if ui, ok := spec["ui-design"].(map[string]any); ok && dropPulse(ui["styles"]) {
		animate(ui)
	}
	if kind != "Definitions" {
		return
	}
	rules, _ := spec["rules"].([]any)
	for _, r := range rules {
		rule, _ := r.(map[string]any)
		if then, ok := rule["then"].(map[string]any); ok && dropPulse(then["looks"]) {
			animate(then)
		}
	}
}

// designFileV7Of is the schema of each design file kind with one of its own at design/v6 (designer/v8) and at design/v7 (designer/v9); every other kind is a resource, defs document.
var designFileV7Of = map[string][2]string{
	"Design":      {"designer/v8/design-file.schema.json", "designer/v9/design-file.schema.json"},
	"Definitions": {"designer/v8/definitions-file.schema.json", "designer/v9/definitions-file.schema.json"},
	"Markers":     {"designer/v8/markers-file.schema.json", "designer/v9/markers-file.schema.json"},
	"Look":        {"designer/v8/look-file.schema.json", "designer/v9/look-file.schema.json"},
	"Animation":   {"designer/v8/animation-file.schema.json", "designer/v9/animation-file.schema.json"},
}

// DesignFileSchemasV7 is the schema a file of kind meets at design/v6, which UpgradeDesignFileV7 reads, and at design/v7, which it gives.
func DesignFileSchemasV7(kind string) (from, to string) {
	if s, ok := designFileV7Of[kind]; ok {
		return s[0], s[1]
	}
	return "designer/v8/defs.schema.json#/$defs/document", "designer/v9/defs.schema.json#/$defs/document"
}

// UpgradeDesignFileV7 is the step for one file of a design from design/v6 to design/v7 (CT-RULE-3): every file takes design/v7, which adds only optional fields (metadata created and changed), and definitions.yml's rules move to rule-kit/v3's given, when and then by the design's 7.3 table (contracts DesignerRulesV9). markers.yml keeps its shape, its marker rules as they are (D640).
// findings is the design's finding kinds, built-in and declared, by name, which a rule's linkedBy moves by: about links for a finding, and a plain kind's refused (linked_about, D684); a linkedBy kind that is in neither findings nor kinds is refused, as the step cannot tell. kinds is every kind the design knows, by name.
// A thing's own ui-design.animation and a rule's then.animation, with a for or none, are kept as written: design/v7 takes both.
// A rule the table cannot move refuses the file with a contracts RuleRefused, so nw-designer project migrate stops and names it.
func UpgradeDesignFileV7(findings Findings, kinds map[string]bool) Step {
	return func(v6 []byte) ([]byte, error) {
		var doc map[string]any
		if err := decodeAsWritten(v6, &doc); err != nil {
			return nil, err
		}
		if doc["apiVersion"] != designFormV6 {
			return nil, fmt.Errorf("not a design/v6 file: apiVersion is %q", doc["apiVersion"])
		}
		kind, _ := doc["kind"].(string)
		from, to := DesignFileSchemasV7(kind)
		if err := contracts.Validate(from, v6); err != nil {
			return nil, fmt.Errorf("not a design/v6 %s file: %w", kind, err)
		}
		doc["apiVersion"] = designFormV7
		if spec, ok := doc["spec"].(map[string]any); ok && kind == "Definitions" {
			if rules, ok := spec["rules"].([]any); ok {
				isFinding := func(k string) (bool, bool) { return findings[k], findings[k] || kinds[k] }
				if err := contracts.DesignerRulesV9(rules, isFinding); err != nil {
					return nil, err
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
			return nil, fmt.Errorf("the step does not give a design/v7 %s file: %w", kind, err)
		}
		return buf.Bytes(), nil
	}
}

// withoutBuiltinAmendments is the Definitions file v5, decoded as doc, without its spec.schemas entries that amend a built-in kind and give neither class nor properties, such as one that only recolours Risk.
// The design/v5 schema refuses such an entry, but v5 Designer's code took it, so released Designers wrote it; design/v6 allows it, so the step checks the rest against design/v5 and carries the entry over unchanged.
// An entry with only one of class and properties is kept, so design/v5 refuses it as before.
func withoutBuiltinAmendments(v5 []byte, doc map[string]any) ([]byte, error) {
	spec, _ := doc["spec"].(map[string]any)
	schemas, _ := spec["schemas"].(map[string]any)
	builtins, err := builtinKindKeys()
	if err != nil {
		return nil, err
	}
	kept := make(map[string]any, len(schemas))
	for key, entry := range schemas {
		fields, _ := entry.(map[string]any)
		_, class := fields["class"]
		_, properties := fields["properties"]
		if fields != nil && !class && !properties && builtins(key) {
			continue
		}
		kept[key] = entry
	}
	if len(kept) == len(schemas) {
		return v5, nil
	}
	copySpec := make(map[string]any, len(spec))
	for k, v := range spec {
		copySpec[k] = v
	}
	copySpec["schemas"] = kept
	copyDoc := make(map[string]any, len(doc))
	for k, v := range doc {
		copyDoc[k] = v
	}
	copyDoc["spec"] = copySpec
	return json.Marshal(copyDoc)
}

// builtinKindKeys tells whether a spec.schemas key is a recolourable built-in kind's, by the first key design/v6's definitions-file schema gives its own patternProperties (designer/v8/definitions-file.schema.json, Block, Risk and the other built-in kinds with a name prefix), so the list is kept in one place.
// Design, which has a patternProperties key of its own after it, is not one: an entry for it with no class and no properties is refused as before.
var builtinKindKeys = sync.OnceValues(func() (func(string) bool, error) {
	_, to := DesignFileSchemas("Definitions")
	text, err := contracts.FS.ReadFile(to)
	if err != nil {
		return nil, err
	}
	var schema struct {
		Properties struct {
			Spec struct {
				Properties struct {
					Schemas struct {
						PatternProperties json.RawMessage `json:"patternProperties"`
					} `json:"schemas"`
				} `json:"properties"`
			} `json:"spec"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(text, &schema); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(schema.Properties.Spec.Properties.Schemas.PatternProperties))
	if open, err := dec.Token(); err != nil || open != json.Delim('{') {
		return nil, fmt.Errorf("%s gives no spec.schemas.patternProperties", to)
	}
	first, err := dec.Token()
	key, ok := first.(string)
	if err != nil || !ok {
		return nil, fmt.Errorf("%s gives no built-in kinds in spec.schemas.patternProperties", to)
	}
	re, err := regexp.Compile(key)
	if err != nil {
		return nil, err
	}
	return re.MatchString, nil
})

// inspectorTabs are the tabs a kind's inspector sections may be given in (designer/v8 design-file.schema.json spec.board.ui.inspector).
var inspectorTabs = []string{"fields", "links", "flows", "drawn"}

// dropUnknownInspectorWords takes out of the Design file doc each word in spec.board.ui.inspector, a kind's list or one of its tabs, that design/v6's inspectorSection enum does not have, and gives a note for each one, with its kind and tab, sorted.
// Neither design/v5 nor design/v6 allows such a word, yet Designer v11.1.0+ wrote one (description) and released Designers drew the inspector without it (inspector_section_unknown), so the step drops it, as they did, before it checks the file against design/v5 (D659).
// Only text is dropped: anything else in a list is kept, so design/v5 refuses it as before.
func dropUnknownInspectorWords(doc map[string]any) ([]string, error) {
	spec, _ := doc["spec"].(map[string]any)
	board, _ := spec["board"].(map[string]any)
	ui, _ := board["ui"].(map[string]any)
	inspector, _ := ui["inspector"].(map[string]any)
	if len(inspector) == 0 {
		return nil, nil
	}
	known, err := inspectorSections()
	if err != nil {
		return nil, err
	}
	var notes []string
	keep := func(where string, list []any) []any {
		kept := list[:0:0]
		for _, item := range list {
			if word, ok := item.(string); ok && !slices.Contains(known, word) {
				notes = append(notes, fmt.Sprintf("%s: dropped %q", where, word))
				continue
			}
			kept = append(kept, item)
		}
		return kept
	}
	for kind, sections := range inspector {
		where := "spec.board.ui.inspector." + kind
		switch sections := sections.(type) {
		case []any:
			inspector[kind] = keep(where, sections)
		case map[string]any:
			for _, tab := range inspectorTabs {
				if list, ok := sections[tab].([]any); ok {
					sections[tab] = keep(where+"."+tab, list)
				}
			}
		}
	}
	sort.Strings(notes)
	return notes, nil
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
