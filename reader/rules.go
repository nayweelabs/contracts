package reader

import "slices"

// Rule works out a missing field's value from the rest of its thing (CT-RULE-7 x-default): holder is the object the field is missing from, as read so far, and around what the product knows of the things around it. ok is false when the rule gives no value, so the field stays missing.
type Rule func(holder map[string]any, around Around) (value any, ok bool)

// LinkTypeByEnds is the rule an untyped Link's type is read by in Designer's first version with markers: about when a finding is at either end, else no value.
const LinkTypeByEnds = "link-type-by-ends"

// ruleOf is every rule an x-default may name, by its name, the one home of each.
var ruleOf = map[string]Rule{
	LinkTypeByEnds: linkTypeByEnds,
}

// Rules is the name of every rule an x-default may name, sorted.
func Rules() []string {
	names := make([]string, 0, len(ruleOf))
	for name := range ruleOf {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// linkTypeByEnds reads a Link's spec, its from and to the ids of its ends: about when around says either is a finding.
func linkTypeByEnds(holder map[string]any, around Around) (any, bool) {
	from, _ := holder["from"].(string)
	to, _ := holder["to"].(string)
	finding := around.Finding != nil && (around.Finding(from) || around.Finding(to))
	if t := LinkTypeOf("", "", finding, nil, nil); t.Type != "" {
		return t.Type, true
	}
	return nil, false
}

// The two link types (designer/v7 defs link.type): about says one thing is about another and has no direction; flow is a hop from one thing to the next.
const (
	LinkAbout = "about"
	LinkFlow  = "flow"
)

// LinkType is a Link's type as LinkTypeOf reads it. Type is the type it is read as: the spec.type the file gives, about or flow, about for an untyped link at a finding, or "" for an untyped link read by its label; Bad says the file wrote a spec.type that is neither, so the link was read as untyped. For an untyped link Flow() is read from the label alone, so one with a traverses label at a finding is both Type about and Flow().
type LinkType struct {
	Type        string
	Bad         bool
	about, flow bool
}

// About is whether the link says one thing is about another, what finding counts and badges read.
func (t LinkType) About() bool { return t.about }

// Flow is whether the link is a hop the checks follow (call graph, coverage, hexagon, legs).
func (t LinkType) Flow() bool { return t.flow }

// LinkTypeOf is the one reading of a Link's type, moved from designer#762. written is its spec.type, "" for none, read first: about or flow decides alone. With none, or a bad one, a link with a finding at an end is about by default, written nowhere (D480); else it means what its label meant before types (designer/v7), each list asked on its own: about when annotates names the label, flow when traverses does. labelKey is the label already folded with Designer's LabelKey (designer/v7 compares labels that way; its one home is Designer), and annotates and traverses are keyed the same way; the default never makes a link flow nor takes flow from it.
// Designer's upgrade step from v7 calls it with finding false to write out the type v7's label gives (Q6 A).
func LinkTypeOf(written, labelKey string, finding bool, annotates, traverses map[string]bool) LinkType {
	switch written {
	case LinkAbout, LinkFlow:
		return LinkType{Type: written, about: written == LinkAbout, flow: written == LinkFlow}
	}
	t := LinkType{Bad: written != "", about: finding || annotates[labelKey], flow: traverses[labelKey]}
	if finding {
		t.Type = LinkAbout
	}
	return t
}

// Findings is the kinds that are findings, by name, which a Link's type is read by.
type Findings map[string]bool

// Touch says whether a Link from a thing of fromKind to one of toKind has a finding at either end, so LinkTypeOf reads it about when it is untyped.
func (f Findings) Touch(fromKind, toKind string) bool { return f[fromKind] || f[toKind] }
