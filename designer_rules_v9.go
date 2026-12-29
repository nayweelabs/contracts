package contracts

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

// designerRuleV9Codes is DesignerRulesV9's own code list: each reason code it refuses a designer/v8 rule with, and why rule-kit/v3 cannot say it as the design's 7.3 table moves rules.
var designerRuleV9Codes = map[string]string{
	"kind_word":     "a kind that is no rule-kit/v3 kind word (a capital, then letters and digits), or Thing, which rule-kit/v3 reads as every kind",
	"not_value":     "a value that starts with !: rule-kit/v3 reads it as not this value",
	"star_value":    `a "*" inside a list of values: rule-kit/v3 reads it as every value`,
	"action_any":    `a when.action of "*" or a list: an action moves to one page fact (7.3, hovered), and a rule-kit/v3 given list is AND`,
	"event_any":     `a when.event of "*" or a list: a rule-kit/v3 when holds at most one event`,
	"linked_kind":   "a linkedBy whose kind is not exactly one known kind: 7.3 moves linkedBy by its one kind, to about links for a finding",
	"linked_about":  "a linkedBy of a plain kind, not a finding: designer/v8 counts a Link of any type at either end, so the owner says which is meant (D684); write it as links.flow.in.K or links.about.K",
	"linked_values": "a linkedBy status that is a list: one filter holds one value per key",
	"timed_product": "a then.for beside looks given as properties or a list, or beside onBlock alone: those are Designer's own actions under then.product, and rule-kit/v3's for goes with looks, look, animation, animate or badge only",
	"for_form":      "a then.for of 0: rule-kit/v3's duration starts with a digit from 1 to 9 (a leading zero is dropped, 05s moving as 5s)",
	"quote_value":   `a linkedBy status holding a double quote: a rule-kit/v3 filter writes such a value quoted, and a quoted value holds no quote`,
}

func refuseDesignerRule(id, code, detail string) error {
	return &RuleRefused{Code: code, Detail: "rule " + id + ": " + detail + "; " + designerRuleV9Codes[code]}
}

// ruleKitKind is a rule-kit/v3 kind word (rule-kit/v3 defs kind).
var ruleKitKind = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)

// ruleKitFor is a then.for rule-kit/v3's duration takes: designer/v8's for is ms or s with no leading zero and not 0.
var ruleKitFor = regexp.MustCompile(`^[1-9][0-9]*(ms|s)$`)

// DesignerRulesV9 moves the rules of one rules list, designer/v8 rules (definitions.yml's spec.rules, a Config's rules in use), to designer/v9's, rule-kit/v3's given, when and then, by the design's 7.3 table, in place, and keeps each rule's meaning but one: a finding's linkedBy reads about links only (7.3).
// given's kind is its bare kinds, a role or group a condition on the one kind given names (Thing with two or more), a view a view item; when's status, label, severity and release are given conditions on Thing, settled the fact Thing.settled or its not, an action the page fact Thing.<action>, linkedBy a path through about links for a finding kind, with its status and settled as one filter, and a plain kind's refused (linked_about, D684); an event is when's one onEvent, and with none when is always.
// then keeps its map: a look's word or id moves to then.look with its for, the key rule-kit/v3 writes (9b, D696), an animation stays then.animation, the key rule-kit/v3 writes (D763), and looks as properties or a list, and onBlock, are Designer's own actions under then.product (designer/v9 defs actions). then: {} stays switched off.
// The step reads the whole list as designer/v8 merges it by id (styles.go:563-636) and writes each entry so that designer/v9's merge gives the same rule: a new rule writes all four parts; an override writes the parts it wrote and any part whose move changed with it, so an entry that writes only when also writes the given its conditions moved into. What designer/v8 draws nothing for is written with then: {} (switched off, 7.3): an entry it does not use (a new rule that leaves a part out, the next of its id being a new rule again), a rule whose given or when is an empty map (it never holds), and an event rule with no for (styles.go:744-746, it draws nothing). isFinding says whether a kind is a finding; known is false for a kind it does not know.
// A rule the table cannot move is refused with a RuleRefused, its code one of designerRuleV9Codes.
func DesignerRulesV9(rules []any, isFinding func(kind string) (finding, known bool)) error {
	// was is each used id's rule as designer/v8 merged it so far, written is the same rule as designer/v9 reads what the step wrote
	was := map[string]map[string]any{}
	written := map[string]map[string]any{}
	for _, r := range rules {
		rule, ok := r.(map[string]any)
		if !ok {
			continue
		}
		id, _ := rule["id"].(string)
		merged, used := was[id]
		if !used {
			if !slices.ContainsFunc(ruleV8Parts, func(part string) bool { _, ok := rule[part]; return !ok }) {
				merged, used = map[string]any{}, true
			}
		}
		if !used {
			offV8Rule(id, rule, isFinding)
			continue
		}
		for _, part := range ruleV8Parts {
			if v, ok := rule[part]; ok {
				merged[part] = v
			}
		}
		was[id] = merged
		target, err := moveV8Rule(id, merged, isFinding)
		if err != nil {
			return err
		}
		before := written[id]
		for _, part := range ruleV8Parts {
			_, wrote := rule[part]
			if wrote || before == nil || !reflect.DeepEqual(before[part], target[part]) {
				rule[part] = target[part]
			} else {
				delete(rule, part)
			}
		}
		written[id] = target
	}
	return nil
}

// ruleV8Parts is what a new designer/v8 rule writes, every one, for Designer to use it.
var ruleV8Parts = []string{"description", "given", "when", "then"}

// moveV8Rule is the designer/v9 rule for one designer/v8 rule as merged, all four parts written, the merged rule left as it is.
func moveV8Rule(id string, merged map[string]any, isFinding func(string) (bool, bool)) (map[string]any, error) {
	out := map[string]any{"description": merged["description"]}
	g, _ := merged["given"].(map[string]any)
	w, _ := merged["when"].(map[string]any)
	_, givenMap := merged["given"].(map[string]any)
	_, whenMap := merged["when"].(map[string]any)
	if givenMap && len(g) == 0 || whenMap && len(w) == 0 {
		// an empty given matches nothing and an empty when never holds, so designer/v8 draws nothing for the rule
		out["given"], out["when"], out["then"] = "*", "always", map[string]any{}
		return out, nil
	}
	items, err := moveGiven(id, merged["given"])
	if err != nil {
		return nil, err
	}
	conditions, newWhen, err := moveWhen(id, merged["when"], isFinding)
	if err != nil {
		return nil, err
	}
	items = append(items, conditions...)
	out["given"], out["when"] = any("*"), newWhen
	if len(items) > 0 {
		out["given"] = items
	}
	then, _ := cloneJSON(merged["then"]).(map[string]any)
	if then == nil {
		then = map[string]any{}
	}
	if _, event := w["event"]; event {
		if _, timed := then["for"]; !timed {
			// designer/v8 draws nothing for an event rule with no for, and reads no onBlock while an event holds (styles.go:726-746)
			then = map[string]any{}
		}
	}
	if err := moveThen(id, then); err != nil {
		return nil, err
	}
	out["then"] = then
	return out, nil
}

// offV8Rule writes an entry designer/v8 does not use switched off, with then: {}: what of its given and when moves stays, and a part that cannot move is left out, as nothing reads it.
func offV8Rule(id string, rule map[string]any, isFinding func(string) (bool, bool)) {
	given, hasGiven := rule["given"]
	when, hasWhen := rule["when"]
	var items, conditions []any
	newWhen := any("always")
	givenErr, whenErr := error(nil), error(nil)
	if hasGiven {
		items, givenErr = moveGiven(id, given)
	}
	if hasWhen {
		conditions, newWhen, whenErr = moveWhen(id, when, isFinding)
	}
	delete(rule, "given")
	delete(rule, "when")
	if hasGiven && givenErr == nil && whenErr == nil {
		items = append(items, conditions...)
		rule["given"] = any("*")
		if len(items) > 0 {
			rule["given"] = items
		}
	}
	if hasWhen && whenErr == nil {
		rule["when"] = newWhen
	}
	rule["then"] = map[string]any{}
}

// cloneJSON is a deep copy of a value decoded from JSON.
func cloneJSON(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = cloneJSON(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = cloneJSON(x)
		}
		return out
	}
	return v
}

// moveGiven moves a designer/v8 given to rule-kit/v3 given items: its bare kinds (a "*" in a list of kinds refused as star_value, as in a list of values), then a role or group as a condition on the one kind it names, else on Thing, then a view item.
func moveGiven(id string, given any) ([]any, error) {
	g, ok := given.(map[string]any)
	if !ok {
		return nil, nil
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
			if s == "*" {
				return nil, refuseDesignerRule(id, "star_value", "given.kind")
			}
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

// moveLinkedBy moves a designer/v8 linkedBy of a finding kind to one path, Thing.links.about.<Kind>, its status and settled one filter on the kind; a plain kind's is refused (linked_about, D684), as designer/v8 counts every Link of it at either end, which no one path says.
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
	if !finding {
		return "", refuseDesignerRule(id, "linked_about", "when.linkedBy.kind "+kind+" is a plain kind; write it as links.flow.in."+kind+" or links.about."+kind)
	}
	path := "Thing.links.about." + kind
	var filter []string
	switch s := l["status"].(type) {
	case string:
		if s != "*" {
			if strings.HasPrefix(s, "!") {
				return "", refuseDesignerRule(id, "not_value", "when.linkedBy.status "+s)
			}
			if strings.Contains(s, `"`) {
				return "", refuseDesignerRule(id, "quote_value", "when.linkedBy.status "+s)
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

// filterValue is a filter's value as rule-kit/v3's path writes it: bare, or quoted when it holds a space, a comma or a ]; one holding a quote is refused before (quote_value).
func filterValue(s string) string {
	if strings.ContainsAny(s, " ,]") {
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

// moveThen moves a designer/v8 then in place: a look's word or id moves from looks to look (rule-kit/v3's written default, 9b), with its for; looks as properties or a list, and onBlock, go under product.
// An animation stays then.animation as written, rule-kit/v3's written default (D763), and a for may go with it as with a look; a for beside looks that go under product is refused, as it would no longer reach them.
func moveThen(id string, then map[string]any) error {
	product := map[string]any{}
	looks, hasLooks := then["looks"]
	if hasLooks {
		if _, word := looks.(string); word {
			then["look"] = looks
		} else {
			product["looks"] = looks
		}
		delete(then, "looks")
	}
	if onBlock, ok := then["onBlock"]; ok {
		product["onBlock"] = onBlock
		delete(then, "onBlock")
	}
	if f, ok := then["for"]; ok {
		text, _ := f.(string)
		_, word := then["look"]
		_, animated := then["animation"]
		if _, inline := product["looks"]; inline || !word && !animated {
			return refuseDesignerRule(id, "timed_product", "then.for "+text)
		}
		// designer/v8's for may start with zeros, 05s being 5s; rule-kit/v3's starts with a digit from 1 to 9
		short := strings.TrimLeft(text, "0")
		if !ruleKitFor.MatchString(short) {
			return refuseDesignerRule(id, "for_form", "then.for "+text)
		}
		then["for"] = short
	}
	if len(product) > 0 {
		then["product"] = product
	}
	return nil
}
