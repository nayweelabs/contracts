package contracts

import (
	"fmt"
	"regexp"
	"strings"
)

// designerRuleV9Codes is DesignerRulesV9's own code list: each reason code it refuses a designer/v8 rule with, and why rule-kit/v3 cannot say it as the design's 7.3 table moves rules.
var designerRuleV9Codes = map[string]string{
	"empty_given":    "an empty given map: designer/v8 matches nothing by it, and a rule-kit/v3 given always matches something",
	"empty_when":     "an empty when map: designer/v8 never holds by it, and a rule-kit/v3 when always can",
	"kind_word":      "a kind that is no rule-kit/v3 kind word (a capital, then letters and digits), or Thing, which rule-kit/v3 reads as every kind",
	"not_value":      "a value that starts with !: rule-kit/v3 reads it as not this value",
	"star_value":     `a "*" inside a list of values: rule-kit/v3 reads it as every value`,
	"action_any":     `a when.action of "*" or a list: an action moves to one page fact (7.3, hovered), and a rule-kit/v3 given list is AND`,
	"event_any":      `a when.event of "*" or a list: a rule-kit/v3 when holds at most one event`,
	"linked_kind":    "a linkedBy whose kind is not exactly one known kind: 7.3 moves linkedBy by its one kind, to about links for a finding and to flow links in for a plain kind",
	"linked_values":  "a linkedBy status that is a list: one filter holds one value per key",
	"timed_product":  "a then.for beside looks given as properties or a list, or beside onBlock alone: those are Designer's own actions under then.product, and rule-kit/v3's for goes with looks, look, animate or badge only",
	"for_form":       "a then.for of 0 or with a leading zero: rule-kit/v3's duration starts with a digit from 1 to 9",
	"split_override": "a later entry of a rule's id that writes given or when but not both, while what the rule's when says moves into given: the merge by id would replace in rule-kit/v3 what designer/v8 kept, or keep what it replaced",
	"made_used":      "a first entry of a rule's id with no given whose when moves into given: the moved rule would say a given designer/v8 never read",
}

func refuseDesignerRule(id, code, detail string) error {
	return &RuleRefused{Code: code, Detail: "rule " + id + ": " + detail + "; " + designerRuleV9Codes[code]}
}

// ruleKitKind is a rule-kit/v3 kind word (rule-kit/v3 defs kind).
var ruleKitKind = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)

// ruleKitFor is a then.for rule-kit/v3's duration takes: designer/v8's for is ms or s with no leading zero and not 0.
var ruleKitFor = regexp.MustCompile(`^[1-9][0-9]*(ms|s)$`)

// DesignerRulesV9 moves the rules of one rules list, designer/v8 rules (definitions.yml's spec.rules, a Config's rules in use), to designer/v9's, rule-kit/v3's given, when and then, by the design's 7.3 table, in place, and keeps each rule's meaning but one: a finding's linkedBy reads about links only (7.3).
// given's kind is its bare kinds, a role or group a condition on the one kind given names (Thing with two or more), a view a view item; when's status, label, severity and release are given conditions on Thing, settled the fact Thing.settled or its not, an action the page fact Thing.<action>, linkedBy a path through about links for a finding kind and flow links in for a plain one, with its status and settled as one filter; an event is when's one onEvent, and with none when is always.
// then keeps its map: a look's word or id stays then.looks with its for, and looks as properties or a list, and onBlock, are Designer's own actions under then.product (designer/v9 defs actions). then: {} stays switched off, and each entry designer/v8 does not use, a new rule that leaves a part out, is written with then: {} so it stays off, though designer/v9 reads a new rule without when as always and merges a later entry of its id into it.
// The merge by id stays: an entry that writes only some fields moves only those, and one whose move would carry when's conditions into another entry's given is refused. isFinding says whether a kind is a finding; known is false for a kind it does not know.
// A rule the table cannot move is refused with a RuleRefused, its code one of designerRuleV9Codes.
func DesignerRulesV9(rules []any, isFinding func(kind string) (finding, known bool)) error {
	crossed := map[string]bool{}
	used := map[string]bool{}
	for _, r := range rules {
		rule, ok := r.(map[string]any)
		if !ok {
			continue
		}
		id, _ := rule["id"].(string)
		_, seen := crossed[id]
		given, hasGiven := rule["given"]
		when, hasWhen := rule["when"]
		// designer/v8 uses a new rule only when it writes all four parts, and a later entry of its id is a new rule again; designer/v9 reads a new rule without when as always (design 5.3) and merges a later entry into it, so each v8 entry that meant not used is switched off by an empty then (7.3), never by a part it leaves out
		off := false
		if !used[id] {
			_, hasDescription := rule["description"]
			_, hasThen := rule["then"]
			used[id] = hasDescription && hasGiven && hasWhen && hasThen
			off = !used[id]
		}
		var items []any
		if hasGiven {
			var err error
			if items, err = moveGiven(id, given); err != nil {
				return err
			}
		}
		var conditions []any
		newWhen := any("always")
		if hasWhen {
			var err error
			if conditions, newWhen, err = moveWhen(id, when, isFinding); err != nil {
				return err
			}
		}
		crosses := len(conditions) > 0
		switch {
		case crosses && !hasGiven && !seen:
			return refuseDesignerRule(id, "made_used", "its when has conditions and it writes no given")
		case crosses && !hasGiven, seen && hasGiven != hasWhen && crossed[id]:
			return refuseDesignerRule(id, "split_override", "this entry writes only one of given and when")
		}
		if hasGiven && hasWhen || !seen {
			crossed[id] = crosses
		}
		if hasGiven {
			items = append(items, conditions...)
			if len(items) == 0 {
				rule["given"] = "*"
			} else {
				rule["given"] = items
			}
		}
		if hasWhen {
			rule["when"] = newWhen
		}
		if off {
			rule["then"] = map[string]any{}
		} else if then, ok := rule["then"].(map[string]any); ok {
			if err := moveThen(id, then); err != nil {
				return err
			}
		}
	}
	return nil
}

// moveGiven moves a designer/v8 given to rule-kit/v3 given items: its bare kinds, then a role or group as a condition on the one kind it names, else on Thing, then a view item.
func moveGiven(id string, given any) ([]any, error) {
	g, ok := given.(map[string]any)
	if !ok {
		return nil, nil
	}
	if len(g) == 0 {
		return nil, refuseDesignerRule(id, "empty_given", "given: {}")
	}
	var kinds []string
	switch k := g["kind"].(type) {
	case string:
		if k != "*" {
			kinds = []string{k}
		}
	case []any:
		for _, x := range k {
			s, _ := x.(string)
			kinds = append(kinds, s)
		}
	}
	items := []any{}
	for _, k := range kinds {
		if !ruleKitKind.MatchString(k) || k == "Thing" {
			return nil, refuseDesignerRule(id, "kind_word", "given.kind "+k)
		}
		items = append(items, k)
	}
	root := "Thing"
	if len(kinds) == 1 {
		root = kinds[0]
	}
	for _, key := range []string{"role", "group"} {
		v, ok := g[key]
		if !ok || v == "*" {
			continue
		}
		value, err := moveValues(id, "given."+key, v)
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{root + "." + key: value})
	}
	if v, ok := g["view"]; ok && v != "*" {
		value, err := moveValues(id, "given.view", v)
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"view": value})
	}
	return items, nil
}

// moveWhen moves a designer/v8 when: the conditions it carries into given, and rule-kit/v3's when, always or the one event.
func moveWhen(id string, when any, isFinding func(string) (bool, bool)) ([]any, any, error) {
	w, ok := when.(map[string]any)
	if !ok {
		return nil, "always", nil
	}
	if len(w) == 0 {
		return nil, nil, refuseDesignerRule(id, "empty_when", "when: {}")
	}
	conditions := []any{}
	for _, key := range []string{"status", "label", "severity", "release"} {
		v, ok := w[key]
		if !ok || v == "*" {
			continue
		}
		value, err := moveValues(id, "when."+key, v)
		if err != nil {
			return nil, nil, err
		}
		conditions = append(conditions, map[string]any{"Thing." + key: value})
	}
	if settled, ok := w["settled"].(bool); ok {
		if settled {
			conditions = append(conditions, "Thing.settled")
		} else {
			conditions = append(conditions, "!Thing.settled")
		}
	}
	if v, ok := w["action"]; ok {
		action, one := v.(string)
		if !one || action == "*" {
			return nil, nil, refuseDesignerRule(id, "action_any", fmt.Sprintf("when.action %v", v))
		}
		conditions = append(conditions, "Thing."+action)
	}
	if v, ok := w["linkedBy"]; ok {
		path, err := moveLinkedBy(id, v, isFinding)
		if err != nil {
			return nil, nil, err
		}
		conditions = append(conditions, path)
	}
	newWhen := any("always")
	if v, ok := w["event"]; ok {
		event, one := v.(string)
		if !one || event == "*" {
			return nil, nil, refuseDesignerRule(id, "event_any", fmt.Sprintf("when.event %v", v))
		}
		newWhen = []any{map[string]any{"onEvent": event}}
	}
	return conditions, newWhen, nil
}

// moveLinkedBy moves a designer/v8 linkedBy to one path: Thing.links.about.<Kind> for a finding kind, Thing.links.flow.in.<Kind> for a plain one, its status and settled one filter on the kind.
func moveLinkedBy(id string, v any, isFinding func(string) (bool, bool)) (string, error) {
	l, _ := v.(map[string]any)
	var kind string
	switch k := l["kind"].(type) {
	case string:
		kind = k
	case []any:
		if len(k) == 1 {
			kind, _ = k[0].(string)
		}
	}
	if kind == "" || kind == "*" {
		return "", refuseDesignerRule(id, "linked_kind", fmt.Sprintf("when.linkedBy.kind %v", l["kind"]))
	}
	if !ruleKitKind.MatchString(kind) || kind == "Thing" {
		return "", refuseDesignerRule(id, "kind_word", "when.linkedBy.kind "+kind)
	}
	finding, known := false, false
	if isFinding != nil {
		finding, known = isFinding(kind)
	}
	if !known {
		return "", refuseDesignerRule(id, "linked_kind", "when.linkedBy.kind "+kind+" is a kind the step does not know, so it cannot tell a finding")
	}
	path := "Thing.links.flow.in." + kind
	if finding {
		path = "Thing.links.about." + kind
	}
	var filter []string
	switch s := l["status"].(type) {
	case string:
		if s != "*" {
			if strings.HasPrefix(s, "!") {
				return "", refuseDesignerRule(id, "not_value", "when.linkedBy.status "+s)
			}
			filter = append(filter, "status="+filterValue(s))
		}
	case []any:
		return "", refuseDesignerRule(id, "linked_values", fmt.Sprintf("when.linkedBy.status %v", s))
	}
	if settled, ok := l["settled"].(bool); ok {
		filter = append(filter, fmt.Sprintf("settled=%t", settled))
	}
	if len(filter) > 0 {
		path += "[" + strings.Join(filter, ",") + "]"
	}
	return path, nil
}

// filterValue is a filter's value as rule-kit/v3's path writes it: bare, or quoted when it holds a space, a comma, a ] or a quote's start.
func filterValue(s string) string {
	if strings.ContainsAny(s, " ,]\"") {
		return `"` + s + `"`
	}
	return s
}

// moveValues keeps one value or a list of values, refusing what rule-kit/v3 reads otherwise: a text that starts with !, and "*" in a list.
func moveValues(id, field string, v any) (any, error) {
	check := func(x any) error {
		if s, ok := x.(string); ok && strings.HasPrefix(s, "!") {
			return refuseDesignerRule(id, "not_value", field+" "+s)
		}
		return nil
	}
	if list, ok := v.([]any); ok {
		for _, x := range list {
			if x == "*" {
				return nil, refuseDesignerRule(id, "star_value", field)
			}
			if err := check(x); err != nil {
				return nil, err
			}
		}
		return list, nil
	}
	return v, check(v)
}

// moveThen moves a designer/v8 then in place: a look's word or id stays looks, with its for; looks as properties or a list, and onBlock, go under product.
func moveThen(id string, then map[string]any) error {
	product := map[string]any{}
	looks, hasLooks := then["looks"]
	if _, word := looks.(string); hasLooks && !word {
		product["looks"] = looks
		delete(then, "looks")
	}
	if onBlock, ok := then["onBlock"]; ok {
		product["onBlock"] = onBlock
		delete(then, "onBlock")
	}
	if f, ok := then["for"]; ok {
		text, _ := f.(string)
		if _, word := then["looks"]; !word {
			return refuseDesignerRule(id, "timed_product", "then.for "+text)
		}
		if !ruleKitFor.MatchString(text) {
			return refuseDesignerRule(id, "for_form", "then.for "+text)
		}
	}
	if len(product) > 0 {
		then["product"] = product
	}
	return nil
}
