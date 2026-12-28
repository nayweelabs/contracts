package reader

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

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

// DesignFileSchemas is the schema a file of kind meets at design/v5, which UpgradeDesignFileV6 reads, and at design/v6, which it gives.
func DesignFileSchemas(kind string) (from, to string) {
	if s, ok := designFileOf[kind]; ok {
		return s[0], s[1]
	}
	return "designer/v6/defs.schema.json#/$defs/document", "designer/v8/defs.schema.json#/$defs/document"
}

// UpgradeDesignFileV6 is the step for one file of a design from design/v5 to design/v6 (CT-RULE-3, Q6 A): every file takes design/v6, and a Link file whose spec gives no type, or one that is neither about nor flow, gets the type its label gave in designer/app/v7, written out, as v8 reads an untyped Link at a finding as about (link-type-by-ends) where v7 read its label.
// labelKey folds a label as Designer compares labels (its LabelKey, whose one home is Designer), and annotates and traverses are the design's features.edges readings, keyed the same way.
// A label that gives neither leaves the Link as it is, so v8 reads it by link-type-by-ends, about at a finding, and else by its label as v7 did; a label in both is refused, as Designer's check refuses it.
func UpgradeDesignFileV6(labelKey func(string) string, annotates, traverses map[string]bool) Step {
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
		if err := contracts.Validate(from, v5); err != nil {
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
