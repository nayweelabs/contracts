package reader

import "slices"

// Rule works out a missing field's value from the rest of its thing (CT-RULE-7 x-default): holder is the object the field is missing from, as read so far, and around what the product knows of the things around it. ok is false when the rule gives no value, so the field stays missing.
type Rule func(holder map[string]any, around Around) (value any, ok bool)

// LinkTypeByEnds is the rule an untyped Link's type is read by in Designer's first version with markers: about when a finding is at either end, else no value.
const LinkTypeByEnds = "link-type-by-ends"

// The rules Designer's fields that its code works out are read by, each from Designer's code as e-designer d306d061b has it; the field's description names the line.
const (
	// NameFromID: a resource's missing name is its id (src/cli/internal/design/resource.go:79-85, Name).
	NameFromID = "name-from-id"
	// NameOfEntry: a missing field is the key its thing is filed under in the object holding it, as a feature's label is its name (src/board/web/components/Inspector.tsx:271), a property's key its name (src/cli/internal/definitions/raw.go:217-227, KeyOf) and a kind's label its kind (src/cli/internal/definitions/kindresolved.go:54-57).
	NameOfEntry = "name-of-entry"
	// AllWhenAbsent: a missing list means every one there is, now and later, which no list written out says, so the field stays missing (src/cli/internal/design/board.go:406-413, drawsOf: none written draws every kind).
	AllWhenAbsent = "all-when-absent"
	// EarlierRuleValue: a rule that overrides one of the same id keeps the earlier rule's value of a field it leaves out; a new rule gives none, and Designer says it is not used (src/cli/internal/definitions/styles.go:607-636).
	EarlierRuleValue = "earlier-rule-value"
	// SendMethodFromInitial: a Request's send with no method sends the request's initial method; with none, no value, and Designer reads the request as unsendable (src/cli/internal/taken/taken.go:288-305, bindingOf).
	SendMethodFromInitial = "send-method-from-initial"
	// ProductDerived: the value is what the product works out from its built-in tables, the design or the machine, which a reader asks it for (Around.Derived); the field's description says how.
	ProductDerived = "product-derived"
)

// ruleOf is every rule an x-default may name, by its name, the one home of each.
var ruleOf = map[string]Rule{
	LinkTypeByEnds:        linkTypeByEnds,
	NameFromID:            nameFromID,
	NameOfEntry:           nameOfEntry,
	AllWhenAbsent:         allWhenAbsent,
	EarlierRuleValue:      earlierRuleValue,
	SendMethodFromInitial: sendMethodFromInitial,
	ProductDerived:        productDerived,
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

// nameFromID is the holder's id, as Designer's Name falls back to ID.
func nameFromID(holder map[string]any, _ Around) (any, bool) {
	id, _ := holder["id"].(string)
	return id, id != ""
}

// nameOfEntry is the key the holder is filed under in the object holding it; none in a list or at the root.
func nameOfEntry(_ map[string]any, around Around) (any, bool) {
	return around.key, around.key != ""
}

// allWhenAbsent gives no value: a missing list is every one, which the field says by staying missing.
func allWhenAbsent(map[string]any, Around) (any, bool) {
	return nil, false
}

// earlierRuleValue is the missing field's value in the earlier rule of the holder's id, as around gives it.
func earlierRuleValue(holder map[string]any, around Around) (any, bool) {
	id, _ := holder["id"].(string)
	if around.EarlierRule == nil || id == "" {
		return nil, false
	}
	earlier, ok := around.EarlierRule(id)
	if !ok {
		return nil, false
	}
	value, ok := earlier[around.field]
	return value, ok
}

// sendMethodFromInitial is the initial method of the Request holding send: Designer sends send.method when it is not empty, else initial.method.
func sendMethodFromInitial(_ map[string]any, around Around) (any, bool) {
	if len(around.up) == 0 {
		return nil, false
	}
	initial, _ := around.up[0]["initial"].(map[string]any)
	method, ok := initial["method"].(string)
	return method, ok && method != ""
}

// productDerived is what the product gives for the field's pointer.
func productDerived(_ map[string]any, around Around) (any, bool) {
	if around.Derived == nil {
		return nil, false
	}
	return around.Derived(around.pointer)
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
