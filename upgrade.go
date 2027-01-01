package contracts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// An upgrade step is Upgrade<Kind>(from []byte) ([]byte, error), one per version step, tested by the pairs in testdata/upgrade/<dir>/<from>-<to>/ (CT-RULE-3).

// reasonOf is the owner's mapping of an error/v1 code to a Problem's type and reason, the one mankit serve writes and every app answers in (ReasonOf); a code not here stays the type, with no reason.
var reasonOf = map[string][2]string{
	// e-designer's own words, as problem/v2 lists them: a reason under its type, and old_form the type old.
	"design_gone":       {"not_found", "design_gone"},
	"unsupported_form":  {"refused", "unsupported_form"},
	"old_form":          {"old", ""},
	"token_refused":     {"refused", "token"},
	"host_refused":      {"refused", "host"},
	"origin_refused":    {"refused", "origin"},
	"not_json":          {"refused", "not_json"},
	"unconfirmed":       {"refused", "unconfirmed"},
	"config_unreadable": {"failed", "config_unreadable"},
	"core_needs_values": {"failed", "core_needs_values"},
	"note_needed":       {"refused", "note_needed"},
	// mankit's and the apps' other words, by the same pattern: failed when the request was fine and the app could not do it, refused when the request is not taken.
	"feature_needs_values":      {"failed", "feature_needs_values"},
	"queue_timeout":             {"failed", "queue_timeout"},
	"not_read_back":             {"failed", "not_read_back"},
	"ticket_lost":               {"failed", "ticket_lost"},
	"queue_unusable":            {"failed", "queue_unusable"},
	"queue_backend_unsupported": {"failed", "queue_backend_unsupported"},
	"change_too_long":           {"failed", "change_too_long"},
	"too_many_streams":          {"refused", "too_many_streams"},
	"too_large":                 {"refused", "too_large"},
}

type errorV1 struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	At      *struct {
		File  string `json:"file"`
		Field string `json:"field"`
	} `json:"at"`
}

const problemAPIVersion = "elderlygate/contracts/problem/v1"

type place struct {
	File string `json:"file,omitempty"`
	Path string `json:"path,omitempty"`
}

type problem struct {
	APIVersion string  `json:"apiVersion"`
	Kind       string  `json:"kind"`
	Type       string  `json:"type"`
	Detail     string  `json:"detail"`
	Reason     string  `json:"reason,omitempty"`
	At         []place `json:"at,omitempty"`
}

// UpgradeEnvelope is the step from envelope/v1 to envelope/v2: ran becomes source unchanged, and each error/v1 item becomes a Problem.
// A code becomes type and reason by the owner's mapping (any other code stays the type), message becomes detail, and at's file and field become one place's file and path.
// Dropped: at's kind and id, as a place has no field for them; at's file when problem/v1 refuses it as a machine path, rather than refusing the whole answer; at itself when nothing is left; and supported, as the version answer lists the versions.
// The app's own apiVersion, kind and data are untouched: they name its contract, not the envelope.
// It is Go only for now, as the readers that mix versions (servers, control-room) are Go; a TypeScript step comes only if a page needs one.
func UpgradeEnvelope(v1 []byte) ([]byte, error) {
	if err := Validate("envelope/v1/envelope.schema.json", v1); err != nil {
		return nil, fmt.Errorf("not an envelope/v1 answer: %w", err)
	}
	var in struct {
		APIVersion string            `json:"apiVersion"`
		Kind       string            `json:"kind"`
		Ran        json.RawMessage   `json:"ran"`
		Data       json.RawMessage   `json:"data"`
		Errors     []json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal(v1, &in); err != nil {
		return nil, err
	}
	out := struct {
		APIVersion string          `json:"apiVersion"`
		Kind       string          `json:"kind"`
		Source     json.RawMessage `json:"source"`
		Data       json.RawMessage `json:"data"`
		Errors     []problem       `json:"errors"`
	}{APIVersion: in.APIVersion, Kind: in.Kind, Source: in.Ran, Data: in.Data, Errors: []problem{}}
	for _, raw := range in.Errors {
		var e errorV1
		if err := json.Unmarshal(raw, &e); err != nil {
			return nil, err
		}
		p := problem{APIVersion: problemAPIVersion, Kind: "Problem", Type: e.Code, Detail: e.Message}
		p.Type, p.Reason = ReasonOf(e.Code)
		if e.At != nil {
			at := place{File: e.At.File, Path: e.At.Field}
			if at.File != "" && !takenFile(at.File) {
				at.File = ""
			}
			if at != (place{}) {
				p.At = []place{at}
			}
		}
		out.Errors = append(out.Errors, p)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	if err := Validate("envelope/v2/envelope.schema.json", buf.Bytes()); err != nil {
		return nil, fmt.Errorf("the upgrade is not an envelope/v2 answer: %w", err)
	}
	return buf.Bytes(), nil
}

// ReasonOf is the type and reason a Problem has for code, an error/v1 code or an app's own word, by the owner's mapping: a word problem/v2 lists as a reason under its type, any other code as the type with no reason. An app answering in problem/v2 calls it, so the mapping has one home.
func ReasonOf(code string) (typ, reason string) {
	if m, ok := reasonOf[code]; ok {
		return m[0], m[1]
	}
	return code, ""
}

// TakenFile is whether a Problem takes file as a place's file: a path inside the folder the app works on, never a machine path; the rule is the same in problem/v1 and v2, and is the schema's alone. An app leaves a file it refuses out of the place.
func TakenFile(file string) bool { return takenFile(file) }

// takenFile is whether problem/v1 takes file as a place's file, so the rule is problem/v1's alone.
func takenFile(file string) bool {
	doc, err := json.Marshal(problem{APIVersion: problemAPIVersion, Kind: "Problem", Type: "x", Detail: "x", At: []place{{File: file}}})
	return err == nil && Validate("problem/v1/problem.schema.json", doc) == nil
}

// UpgradeMankit is the step from mankit/v1 to mankit/v2 for an answer mankit gives every app: the envelope step, as the data is the same in both.
// The app's own apiVersion and contract are untouched, as with UpgradeEnvelope: the app's own step names its contract.
func UpgradeMankit(v1 []byte) ([]byte, error) {
	var head struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(v1, &head); err != nil {
		return nil, err
	}
	if !mankitAnswer(head.Kind) {
		return nil, fmt.Errorf("not an answer mankit gives every app: kind %q", head.Kind)
	}
	if err := Validate(MankitSchema("v1", head.Kind), v1); err != nil {
		return nil, fmt.Errorf("not a mankit/v1 %s: %w", head.Kind, err)
	}
	enveloped, err := UpgradeEnvelope(v1)
	if err != nil {
		return nil, err
	}
	var doc any
	if err := decodeAsWritten(enveloped, &doc); err != nil {
		return nil, err
	}
	return encodeChecked(doc, MankitSchema("v2", head.Kind))
}

// UpgradeRuleKitRule is the step from a rule file of naywee/rule-kit/rule/v1 to v2: v2 only adds notify's optional as, so every v1 file is v2 content and only its apiVersion changes.
func UpgradeRuleKitRule(v1 []byte) ([]byte, error) {
	if err := Validate("rule-kit/v1/rule.schema.json", v1); err != nil {
		return nil, fmt.Errorf("not a naywee/rule-kit/rule/v1 file: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v1, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = "naywee/rule-kit/rule/v2"
	return encodeChecked(doc, "rule-kit/v2/rule.schema.json")
}

// ruleKitAnswerV2 is the rule-kit/v2 schema file of each answer kind of naywee/rule-kit/app/v2; the other kinds of app/v1 hold no rule and stay app/v1 answers.
var ruleKitAnswerV2 = map[string]string{"RuleList": "rule-list", "RuleShow": "rule-show", "RuleSaved": "rule-saved"}

// UpgradeRuleKitAnswerV2 is the step from a naywee/rule-kit/app/v1 answer to app/v2, for RuleList, RuleShow and RuleSaved, the answers that carry a rule: apiVersion becomes app/v2, source.contract v2, and each rule it carries, data.rule or each of data.rows' rule, moves by UpgradeRuleKitRule. Every other field is kept as written; a kind with no app/v2 form is refused.
func UpgradeRuleKitAnswerV2(v1 []byte) ([]byte, error) {
	var head struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(v1, &head); err != nil {
		return nil, err
	}
	file, ok := ruleKitAnswerV2[head.Kind]
	if !ok {
		return nil, fmt.Errorf("kind %q has no naywee/rule-kit/app/v2 form, it stays an app/v1 answer", head.Kind)
	}
	if err := Validate("rule-kit/v1/"+file+".schema.json", v1); err != nil {
		return nil, fmt.Errorf("not a naywee/rule-kit/app/v1 %s answer: %w", head.Kind, err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v1, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = "naywee/rule-kit/app/v2"
	doc["source"].(map[string]any)["contract"] = "v2"
	data := doc["data"].(map[string]any)
	holders := []map[string]any{data}
	if head.Kind == "RuleList" {
		holders = nil
		for _, row := range data["rows"].([]any) {
			holders = append(holders, row.(map[string]any))
		}
	}
	for _, h := range holders {
		rule, err := json.Marshal(h["rule"])
		if err != nil {
			return nil, err
		}
		moved, err := UpgradeRuleKitRule(rule)
		if err != nil {
			return nil, err
		}
		var v2 any
		if err := decodeAsWritten(moved, &v2); err != nil {
			return nil, err
		}
		h["rule"] = v2
	}
	return encodeChecked(doc, "rule-kit/v2/"+file+".schema.json")
}

// ruleV3Codes is UpgradeRuleKitRuleV3's own code list: each reason code it refuses a rule with, and what rule-kit/v3 cannot say.
// Comparing as text (N2) also changes what no code can catch, as it is in the event, not the rule: a rule's 7 no longer matches an event's 7.0, and a rule's false now matches an event's text "false", which v2 kept apart.
var ruleV3Codes = map[string]string{
	"null_data":    "a when.data value null: v2 matches only a field that is null, a v3 condition with no value holds when the field is there at all",
	"not_value":    "a when.data text that starts with !: v3 reads it as not this value",
	"star_value":   `a when.data text "*": v3 reads it as every value`,
	"event_id":     "a placeholder {id}: the Event kind has no id fact (rule-kit/v3 defs eventFacts)",
	"notify_word":  "a notify.as word that is not one of the meanings in rule-kit/v3 defs meaning",
	"bad_template": "a text in an event action's data that is not a v2 template, so its placeholders cannot be moved",
	"number_form":  "a when.data number not in its plain form (7.0, 1e3, -0): v2 matches it by value, v3 compares it as text, as written (N2), so it would stop matching the plain number",
}

// ruleV3Plain is a JSON number in its plain form: no exponent, no fraction ending in 0, no leading zero and no -0, so its text is the one v3 compares an event's number by.
var ruleV3Plain = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]*[1-9])?$`)

// RuleRefused is a rule UpgradeRuleKitRuleV3 cannot say in rule-kit/v3, with its reason code from the step's code list, so a reader skips that rule alone and logs the code (D417).
type RuleRefused struct {
	Code   string
	Detail string
}

func (e *RuleRefused) Error() string {
	return "rule-kit/v3 cannot say this rule (" + e.Code + "): " + e.Detail
}

func refuseRule(code, detail string) error {
	return &RuleRefused{Code: code, Detail: detail + "; " + ruleV3Codes[code]}
}

// UpgradeRuleKitRuleV3 is the step from a rule file of naywee/rule-kit/rule/v2 to v3, by the design's 7.3 row for rule-kit: the thing is the event itself, so given.source becomes the given item Event.source and each when.data field the given item Event.data.<field>, in the order of their paths, and when.event becomes when: [ onEvent: <type> ].
// A v1 file goes v1 to v2 (UpgradeRuleKitRule) to v3. Every placeholder becomes its Event path ({subject} is {Event.subject}, {data.number} is {Event.data.number}), in notify.text, run's args and env, and the texts of an event action's data. Values are kept as written; a when.data number is kept only in its plain form, as v3 compares it as text.
// v2's defaults are written where v3's differ (CT-RULE-7): an event action with no data sends an empty object in v2, so it gets data: {}. A notify with no as keeps none, as v2's fallback is the product's and v3's is info.
// A rule v3 cannot say is refused with a RuleRefused, its code one of ruleV3Codes.
func UpgradeRuleKitRuleV3(old []byte) ([]byte, error) {
	var head struct {
		APIVersion string `json:"apiVersion"`
	}
	if json.Unmarshal(old, &head) == nil && head.APIVersion == "naywee/rule-kit/rule/v1" {
		v2, err := UpgradeRuleKitRule(old)
		if err != nil {
			return nil, err
		}
		old = v2
	}
	if err := Validate("rule-kit/v2/rule.schema.json", old); err != nil {
		return nil, fmt.Errorf("not a naywee/rule-kit/rule/v2 file: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(old, &doc); err != nil {
		return nil, err
	}
	spec := doc["spec"].(map[string]any)
	given := []any{map[string]any{"Event.source": spec["given"].(map[string]any)["source"]}}
	when := spec["when"].(map[string]any)
	data, _ := when["data"].(map[string]any)
	fields := make([]string, 0, len(data))
	for field := range data {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	for _, field := range fields {
		value := data[field]
		text, isText := value.(string)
		switch {
		case value == nil:
			return nil, refuseRule("null_data", "when.data."+field)
		case isText && strings.HasPrefix(text, "!"):
			return nil, refuseRule("not_value", "when.data."+field)
		case isText && text == "*":
			return nil, refuseRule("star_value", "when.data."+field)
		}
		if n, ok := value.(json.Number); ok && (!ruleV3Plain.MatchString(n.String()) || n.String() == "-0") {
			return nil, refuseRule("number_form", "when.data."+field+" "+n.String())
		}
		given = append(given, map[string]any{"Event.data." + field: value})
	}
	spec["given"] = given
	spec["when"] = []any{map[string]any{"onEvent": when["event"]}}
	for _, item := range spec["then"].([]any) {
		if err := ruleV3Action(item.(map[string]any)); err != nil {
			return nil, err
		}
	}
	doc["apiVersion"] = "naywee/rule-kit/rule/v3"
	return encodeChecked(doc, "rule-kit/v3/rule.schema.json")
}

// ruleV3Action moves one v2 then item: its texts' placeholders to Event paths, notify.as kept only as a v3 meaning, and an event's missing data written as the empty object v2 sends.
func ruleV3Action(item map[string]any) error {
	if notify, ok := item["notify"].(map[string]any); ok {
		if as, ok := notify["as"]; ok {
			meaning, err := schemaAt("rule-kit/v3/defs.schema.json#/$defs/meaning")
			if err != nil {
				return err
			}
			if meaning.Validate(as) != nil {
				return refuseRule("notify_word", fmt.Sprintf("notify.as %v", as))
			}
		}
		text, err := ruleV3Template(notify["text"].(string))
		if err != nil {
			return err
		}
		notify["text"] = text
	}
	if run, ok := item["run"].(map[string]any); ok {
		for _, key := range []string{"args", "env"} {
			if values, ok := run[key]; ok {
				moved, err := ruleV3Texts(values)
				if err != nil {
					return err
				}
				run[key] = moved
			}
		}
	}
	if event, ok := item["event"].(map[string]any); ok {
		data, ok := event["data"]
		if !ok {
			data = map[string]any{}
		}
		moved, err := ruleV3Texts(data)
		if err != nil {
			return err
		}
		event["data"] = moved
	}
	return nil
}

// ruleV3Texts moves the placeholders of every text in v, at any depth.
func ruleV3Texts(v any) (any, error) {
	switch v := v.(type) {
	case string:
		return ruleV3Template(v)
	case []any:
		for i, item := range v {
			moved, err := ruleV3Texts(item)
			if err != nil {
				return nil, err
			}
			v[i] = moved
		}
	case map[string]any:
		for key, item := range v {
			moved, err := ruleV3Texts(item)
			if err != nil {
				return nil, err
			}
			v[key] = moved
		}
	}
	return v, nil
}

// ruleV3Template is a v2 template with each placeholder as its Event path; {{ and }} stay as written. The text is checked against rule-kit/v2 defs template first, so every { that is not {{ opens a v2 placeholder.
func ruleV3Template(text string) (string, error) {
	template, err := schemaAt("rule-kit/v2/rule.schema.json#/$defs/template")
	if err != nil {
		return "", err
	}
	if template.Validate(text) != nil {
		return "", refuseRule("bad_template", fmt.Sprintf("%q", text))
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		switch rest := text[i:]; {
		case strings.HasPrefix(rest, "{{"), strings.HasPrefix(rest, "}}"):
			b.WriteString(rest[:2])
			i += 2
		case rest[0] == '{':
			end := strings.IndexByte(rest, '}')
			name := rest[1:end]
			if name == "id" {
				return "", refuseRule("event_id", fmt.Sprintf("%q", text))
			}
			b.WriteString("{Event." + name + "}")
			i += end + 1
		default:
			b.WriteByte(rest[0])
			i++
		}
	}
	return b.String(), nil
}

// The words mankit/v3's LicenseShow gives for v2's, by field: a state and where a feature is unlocked from. Only the words of an answer that lists no license are here, as the step refuses the others.
var (
	licenseStateV3 = map[string]string{"none": "free", "trial": "trial", "trial-ended": "free"}
	licenseFromV3  = map[string]string{"trial": "trial", "none": "none"}
)

// UpgradeLicenseShow is the step from mankit/v2 to mankit/v3 for LicenseShow, the one answer mankit/v3 changes. A v2 license has no id or place, which v3 gives every license, so an answer that lists one (an org, product or person's trial key) is refused rather than guessed. v3's license show lists no license and no refused file, as license list gives those (license-list.schema.json), so an answer that names a refused file is refused too, rather than dropping it.
// A release-trial is not a license in v3 (ADR-L9): a started one becomes data.trial, its trialEnds the trial's until; one not started is dropped, as v3's trial always has a start, and when its offer had ended v2's sentence is dropped too, as v3 never says a trial offer ended, unless a started trial is in data.trial, as the sentence is then about that trial. Two started trials are refused.
// Each word becomes v3's (licenseStateV3, licenseFromV3); warn and the rest mean the same in both, so they stay; endedOn cannot occur, as a v2 answer with an ended license is refused and v3 gives endedOn only beside one. A word v3 has none for, and a feature id v3 refuses (G-STACK-17), are refused.
// The app's own apiVersion and contract are untouched, as with UpgradeMankit: the app's own step names its contract.
func UpgradeLicenseShow(v2 []byte) ([]byte, error) {
	if err := Validate(MankitSchema("v2", "LicenseShow"), v2); err != nil {
		return nil, fmt.Errorf("not a mankit/v2 LicenseShow: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v2, &doc); err != nil {
		return nil, err
	}
	data := doc["data"].(map[string]any)
	if len(data["refused"].([]any)) > 0 {
		return nil, fmt.Errorf("mankit/v3's license show names no refused file, which license list gives")
	}
	delete(data, "refused")
	endedOffer := false
	for _, l := range data["licenses"].([]any) {
		license := l.(map[string]any)
		if license["kind"] != "release-trial" {
			return nil, fmt.Errorf("mankit/v2 gives the %s license no id or place, which mankit/v3 needs", license["kind"])
		}
		ends, started := license["trialEnds"]
		if !started {
			if license["ended"] == true {
				endedOffer = true
			}
			continue
		}
		if _, two := data["trial"]; two {
			return nil, fmt.Errorf("two started trials have no mankit/v3 form")
		}
		trial := map[string]any{"until": ends, "daysLeft": license["daysLeft"], "ended": license["ended"]}
		if window, ok := license["window"]; ok {
			trial["window"] = window
		}
		data["trial"] = trial
	}
	if _, ok := data["trial"]; !ok && endedOffer {
		delete(data, "sentence")
	}
	delete(data, "licenses")
	state, ok := licenseStateV3[data["state"].(string)]
	if !ok {
		return nil, fmt.Errorf("a %s state has no mankit/v3 word", data["state"])
	}
	data["state"] = state
	for _, f := range data["features"].([]any) {
		feature := f.(map[string]any)
		from, ok := licenseFromV3[feature["from"].(string)]
		if !ok {
			return nil, fmt.Errorf("a feature from %s has no mankit/v3 word", feature["from"])
		}
		feature["from"] = from
	}
	return encodeChecked(doc, MankitSchema("v3", "LicenseShow"))
}

const (
	licenserV1 = "elderlygate/licenser/app/v1"
	licenserV2 = "elderlygate/licenser/app/v2"
	licenserV3 = "naywee/licenser/app/v3"
	licenserV4 = "naywee/licenser/app/v4"
)

// licenseKindV2 is the kind licenser/v2 signs for each licenser/v1 kind it has one for; a trial or release-trial is not a license in mankit/v3 (ADR-L9), so it has none.
var licenseKindV2 = map[string]string{"org": "license", "product": "license"}

// UpgradeLicenser is the step from licenser/app/v1 to v2: the envelope step, then the app's own form and contract, and for LicenseCreate the license kind (licenseKindV2).
// A trial or release-trial is refused, and so is a license mankit/v3's payload refuses, such as a feature id not in G-STACK-17's form, rather than guessed.
func UpgradeLicenser(v1 []byte) ([]byte, error) {
	var head struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
	}
	if err := json.Unmarshal(v1, &head); err != nil {
		return nil, err
	}
	if head.APIVersion != licenserV1 {
		return nil, fmt.Errorf("not a licenser/app/v1 answer: apiVersion is %q", head.APIVersion)
	}
	if err := Validate(LicenserSchema("v1", head.Kind), v1); err != nil {
		return nil, fmt.Errorf("not a licenser/app/v1 %s: %w", head.Kind, err)
	}
	enveloped, err := UpgradeEnvelope(v1)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := decodeAsWritten(enveloped, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = licenserV2
	doc["source"].(map[string]any)["contract"] = "v2"
	if head.Kind == "LicenseCreate" {
		data := doc["data"].(map[string]any)
		kind, ok := licenseKindV2[data["kind"].(string)]
		if !ok {
			return nil, fmt.Errorf("a %s has no licenser/app/v2 form: it signs only the license kind", data["kind"])
		}
		data["kind"] = kind
	}
	return encodeChecked(doc, LicenserSchema("v2", head.Kind))
}

// UpgradeLicenserV3 is the step from licenser/app/v2 to v3: the envelope step to envelope/v3, then the app's own form, naywee/licenser/app/v3, and contract. The data is the same in both.
func UpgradeLicenserV3(v2 []byte) ([]byte, error) {
	var head struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
	}
	if err := json.Unmarshal(v2, &head); err != nil {
		return nil, err
	}
	if head.APIVersion != licenserV2 {
		return nil, fmt.Errorf("not a licenser/app/v2 answer: apiVersion is %q", head.APIVersion)
	}
	if err := Validate(LicenserSchema("v2", head.Kind), v2); err != nil {
		return nil, fmt.Errorf("not a licenser/app/v2 %s: %w", head.Kind, err)
	}
	up, err := UpgradeEnvelopeV3(v2)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := decodeAsWritten(up, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = licenserV3
	doc["source"].(map[string]any)["contract"] = "v3"
	return encodeChecked(doc, LicenserSchema("v3", head.Kind))
}

// UpgradeLicenserV4 is the step from licenser/app/v3 to v4, both on envelope/v3: the app's own form and contract for a KeyList.
// A LicenseCreate is refused, as UpgradeLicenser refuses a trial: it names the license/v3 file nw-licenser signed, a v4 one names a license/v4 file, and no step signs a file again.
func UpgradeLicenserV4(v3 []byte) ([]byte, error) {
	var head struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
	}
	if err := json.Unmarshal(v3, &head); err != nil {
		return nil, err
	}
	if head.APIVersion != licenserV3 {
		return nil, fmt.Errorf("not a licenser/app/v3 answer: apiVersion is %q", head.APIVersion)
	}
	if err := Validate(LicenserSchema("v3", head.Kind), v3); err != nil {
		return nil, fmt.Errorf("not a licenser/app/v3 %s: %w", head.Kind, err)
	}
	if head.Kind == "LicenseCreate" {
		return nil, fmt.Errorf("a licenser/app/v3 LicenseCreate names a license/v3 file it signed; licenser/app/v4 answers only for a license/v4 file")
	}
	var doc map[string]any
	if err := decodeAsWritten(v3, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = licenserV4
	doc["source"].(map[string]any)["contract"] = "v4"
	return encodeChecked(doc, LicenserSchema("v4", head.Kind))
}

// LicenserSchema is the schema of a licenser answer kind.
func LicenserSchema(version, kind string) string {
	return "licenser/" + version + "/" + schemaFile(kind)
}

const (
	hubmanV1 = "naywee/hubman/app/v1"
	hubmanV2 = "naywee/hubman/app/v2"
)

// UpgradeHubman is the step from hubman/app/v1 to v2 for every answer kind of v1: v1 is on envelope/v2 and v2 on envelope/v3, and every field of a v1 answer means the same in v2, so the envelope steps (each Problem becomes problem/v2), then the app's own form and contract.
// A v1 Error, the answer of a failed run, has no hubman/v1 schema, so it is checked against envelope/v2 and passed through the same way.
// A v1 answer's errors stay where they are, as problem/v2: v1 gives a problem it worked around (a latest release not looked up, a failed help command) in errors, and the step cannot tell which row or field it belongs to.
// hubman's files are not answers: a Catalog moves with UpgradeHubmanCatalog and installed/v1 keeps its form, so a Catalog or Installed is refused here, as is anything that is not a v1 answer.
func UpgradeHubman(v1 []byte) ([]byte, error) {
	var head struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
	}
	if err := json.Unmarshal(v1, &head); err != nil {
		return nil, err
	}
	if head.APIVersion != hubmanV1 {
		return nil, fmt.Errorf("not a hubman/app/v1 answer: apiVersion is %q", head.APIVersion)
	}
	from := HubmanSchema("v1", head.Kind)
	if head.Kind == "Error" {
		from = "envelope/v2/envelope.schema.json"
	}
	if err := Validate(from, v1); err != nil {
		return nil, fmt.Errorf("not a hubman/app/v1 %s: %w", head.Kind, err)
	}
	enveloped, err := UpgradeEnvelopeV3(v1)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := decodeAsWritten(enveloped, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = hubmanV2
	doc["source"].(map[string]any)["contract"] = "v2"
	doc["data"] = swapForm(doc["data"], problemAPIVersion, problemV2)
	return encodeChecked(doc, HubmanSchema("v2", head.Kind))
}

// HubmanSchema is the schema of a hubman answer kind.
func HubmanSchema(version, kind string) string {
	return "hubman/" + version + "/" + schemaFile(kind)
}

// UpgradeHubmanCatalog is the step from hubman's catalog.yaml in naywee/hubman/catalog/v1 to v2, read as JSON: the same shape but for supported_from, which v1 never had, so only its apiVersion changes and no product is supported yet.
func UpgradeHubmanCatalog(v1 []byte) ([]byte, error) {
	if err := Validate("hubman/v1/catalog.schema.json", v1); err != nil {
		return nil, fmt.Errorf("not a naywee/hubman/catalog/v1 file: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v1, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = "naywee/hubman/catalog/v2"
	return encodeChecked(doc, "hubman/v2/catalog.schema.json")
}

const (
	designerV1   = "elderlygate/designer/app/v1"
	designerV2   = "naywee/designer/app/v2"
	designFormV2 = "elderlygate/designer/design/v2"
	designFormV3 = "naywee/designer/design/v3"
	designFormV4 = "naywee/designer/design/v4"
	designFormV5 = "naywee/designer/design/v5"
	designFormV6 = "naywee/designer/design/v6"
	designFormV7 = "naywee/designer/design/v7"
)

// UpgradeDesigner is the step from designer/app/v1 to v2: the envelope steps to envelope/v3, then the app's own form and contract, the design files' form inside the data (design/v2 to design/v3), and for Config the readings v2 keeps and the styles, colours, kind and label styles, rules and kinds v1 never had, given empty. A ConfigPath and a ConfigConfirm are refused, as v2 has neither (mankit answers them), and so is a Board, as v2's resolved board and components are e-designer's to work out.
// A v1 Version answer has no v2 kind: every app's version answer is contracts version/v1.
// An answer that names a resource, by its id or its file's path, is refused rather than guessed: design/v3 gives every resource a new id when its design is upgraded (ADR-ID-3), which a v1 answer cannot know. Only the kinds in namesNoResource, and an answer whose data is empty, are taken; a DesignList whose design.yml has a focus names resources too.
func UpgradeDesigner(v1 []byte) ([]byte, error) {
	var head struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
	}
	if err := json.Unmarshal(v1, &head); err != nil {
		return nil, err
	}
	if head.APIVersion != designerV1 {
		return nil, fmt.Errorf("not a designer/app/v1 answer: apiVersion is %q", head.APIVersion)
	}
	if head.Kind == "Version" {
		return nil, fmt.Errorf("designer/app/v2 has no Version: the version answer is contracts version/v1")
	}
	if head.Kind == "ConfigPath" {
		return nil, fmt.Errorf("designer/app/v2 has no ConfigPath: where things are kept is mankit's location list")
	}
	if head.Kind == "ConfigConfirm" {
		return nil, fmt.Errorf("designer/app/v2 has no ConfigConfirm: confirm styles are mankit's config set confirm.<type>")
	}
	if head.Kind == "Board" {
		return nil, fmt.Errorf("a designer/app/v2 Board holds the board resolved and every component as read, which only e-designer works out")
	}
	if err := Validate(DesignerSchema("v1", head.Kind), v1); err != nil {
		return nil, fmt.Errorf("not a designer/app/v1 %s: %w", head.Kind, err)
	}
	var body struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(v1, &body); err != nil {
		return nil, err
	}
	if offByEnv(body.Data) {
		return nil, errOffByEnv(head.Kind)
	}
	if (!namesNoResource[head.Kind] && !emptyData(body.Data)) || (head.Kind == "DesignList" && focusesSomething(body.Data)) {
		return nil, fmt.Errorf("a designer/app/v1 %s names resources by the ids they had before design/v3, whose new ids only the design's upgrade gives (ADR-ID-3)", head.Kind)
	}
	enveloped, err := UpgradeEnvelope(v1)
	if err == nil {
		enveloped, err = UpgradeEnvelopeV3(enveloped)
	}
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := decodeAsWritten(enveloped, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = designerV2
	doc["source"].(map[string]any)["contract"] = "v2"
	doc["data"] = swapForm(doc["data"], designFormV2, designFormV3)
	if head.Kind == "Config" {
		upConfig(doc["data"].(map[string]any))
	}
	return encodeChecked(doc, DesignerSchema("v2", head.Kind))
}

// upConfig gives the readings designer/app/v2 has, its statuses read from the list the status property names in the definitions as v1 gave them, and the styles, colours, kind and label styles, rules and resolved kinds a v1 answer never said as empty, never guessed.
func upConfig(data map[string]any) {
	if readings, ok := data["readings"].(map[string]any); ok {
		readings["statuses"] = statusesOf(data["definitions"])
	}
	data["styles"] = map[string]any{}
	data["colors"] = map[string]any{}
	data["kindStyles"] = map[string]any{}
	data["labelStyles"] = map[string]any{}
	data["rules"] = []any{}
	data["kinds"] = map[string]any{}
}

// statusesOf is each status of the list the property at state.status names, in lower case and once, with what it means; empty when the definitions name none.
func statusesOf(definitions any) []any {
	out := []any{}
	defs, _ := definitions.(map[string]any)
	props, _ := defs["properties"].(map[string]any)
	// By property name in order, so two properties at state.status always give the same one.
	names := make([]string, 0, len(props))
	for n := range props {
		names = append(names, n)
	}
	sort.Strings(names)
	var name string
	for _, n := range names {
		if prop, _ := props[n].(map[string]any); prop["key"] == "state.status" {
			name, _ = prop["values"].(string)
			break
		}
	}
	vocabulary, _ := defs["vocabulary"].(map[string]any)
	list, _ := vocabulary[name].([]any)
	seen := map[string]bool{}
	for _, entry := range list {
		s := map[string]any{"settled": false}
		switch e := entry.(type) {
		case string:
			s["value"] = e
		case map[string]any:
			s["value"], _ = e["value"].(string)
			if e["settled"] == true {
				s["settled"] = true
			}
			if note, ok := e["note"].(string); ok && note != "" {
				s["note"] = note
			}
		}
		value := strings.ToLower(s["value"].(string))
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		s["value"] = value
		out = append(out, s)
	}
	return out
}

// namesNoResource is the designer/app/v1 answer kinds that carry no resource's id or path, so their data means the same at design/v3; every other kind's is refused.
var namesNoResource = map[string]bool{
	"DesignList": true, "ProjectList": true, "Config": true, "ConfigPaths": true,
	"FeatureList": true, "AgentInstructionsShow": true, "Views": true, "Revision": true, "Help": true,
}

// offByEnv is whether data, a feature list's rows or a license show's features, holds a feature closed by env, whose v4 row names the variable (mankit/v4 defs featureState) that an older answer does not hold.
func offByEnv(data json.RawMessage) bool {
	var rows []struct {
		By string `json:"by"`
	}
	var show struct {
		Features []struct {
			By string `json:"by"`
		} `json:"features"`
	}
	if json.Unmarshal(data, &rows) != nil && json.Unmarshal(data, &show) == nil {
		rows = show.Features
	}
	for _, r := range rows {
		if r.By == "env" {
			return true
		}
	}
	return false
}

// errOffByEnv refuses an answer of kind holding a feature closed by env: its v4 row names the variable, which only the app builds, so the app is asked again on envelope/v3.
func errOffByEnv(kind string) error {
	return fmt.Errorf("a %s with a feature off by env has no v4 form here: its v4 row names the variable, which only the app builds; ask the app again on envelope/v3", kind)
}

// focusesSomething is whether a DesignList names a design whose design.yml focuses on resources, its focus.items holding the ids they had before design/v3.
func focusesSomething(data json.RawMessage) bool {
	var list []struct {
		Design struct {
			Spec struct {
				Focus struct {
					Items []json.RawMessage `json:"items"`
				} `json:"focus"`
			} `json:"spec"`
		} `json:"design"`
	}
	if json.Unmarshal(data, &list) != nil {
		return false
	}
	for _, d := range list {
		if len(d.Design.Spec.Focus.Items) > 0 {
			return true
		}
	}
	return false
}

// emptyData is whether an answer's data says nothing, as an answer that only carries errors, so it names no resource.
func emptyData(data json.RawMessage) bool {
	switch strings.TrimSpace(string(data)) {
	case "", "null", "[]", "{}":
		return true
	}
	return false
}

// swapForm changes every apiVersion in the data that names the design form from to the form to, as a design file inside an answer is written in its contract's form.
func swapForm(v any, from, to string) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if k == "apiVersion" && x == from {
				t[k] = to
				continue
			}
			t[k] = swapForm(x, from, to)
		}
	case []any:
		for i, x := range t {
			t[i] = swapForm(x, from, to)
		}
	}
	return v
}

const designerV3 = "naywee/designer/app/v3"

// UpgradeDesignerV3 is the step from designer/app/v2 to v3: both are on envelope/v3, and v3 adds fields, each optional, and the kind IconList, so every v2 answer keeps its data and takes v3's form and contract.
// A v2 icon is always a glyph of one or two characters, which v3 reads as a glyph too, as an icon name is three characters or more (defs iconName).
// The one field v3 drops is a Board's display.findingRail, as the board has no finding rail any more; nothing else depends on it.
func UpgradeDesignerV3(v2 []byte) ([]byte, error) {
	var doc map[string]any
	if err := decodeAsWritten(v2, &doc); err != nil {
		return nil, err
	}
	kind, _ := doc["kind"].(string)
	if doc["apiVersion"] != designerV2 {
		return nil, fmt.Errorf("not a designer/app/v2 answer: apiVersion is %q", doc["apiVersion"])
	}
	if err := Validate(DesignerSchema("v2", kind), v2); err != nil {
		return nil, fmt.Errorf("not a designer/app/v2 %s: %w", kind, err)
	}
	if kind == "Board" {
		dropFindingRail(doc["data"])
	}
	doc["apiVersion"] = designerV3
	doc["source"].(map[string]any)["contract"] = "v3"
	return encodeChecked(doc, DesignerSchema("v3", kind))
}

// dropFindingRail takes display.findingRail out of a v2 Board's resolved board, which v2 requires and v3 does not have.
func dropFindingRail(data any) {
	board, _ := data.(map[string]any)
	resolved, _ := board["resolved"].(map[string]any)
	if display, ok := resolved["display"].(map[string]any); ok {
		delete(display, "findingRail")
	}
}

const designerV4 = "naywee/designer/app/v4"

// oldColour is every colour name designer/v3's theme had that v4's Set B does not mean the same, each with the name it is now (owner decisions D3 and D4, the table designer's project migrate rewrites designs by): the names that went, and accent and warn, which Set B reuses for other colours, so an old accent (orange) is warn and an old warn (amber) is caution.
// Every answer of designer/v3 is old, so the reused names are rewritten too; the rewrite is by one lookup, never chained.
var oldColour = map[string]string{
	"sec": "good", "sec-soft": "good-soft",
	"blue": "accent", "blue-soft": "accent-soft",
	"bg-soft": "ground", "panel-soft": "raised", "line-soft": "divider",
	"ink-soft": "line", "muted-soft": "line", "dots": "faint",
	"accent": "warn", "accent-soft": "warn-soft",
	"warn": "caution", "warn-soft": "caution-soft",
}

// oldLook is each built-in look designer/v3 had that v4 drops, with the look that takes its place.
var oldLook = map[string]string{"accent": "emphasis", "settled": "soft", "pending": "plain", "problem": "emphasis"}

// colourKeys is every key of an answer that holds a colour name: the style properties that do (defs styleProperties and boxStyle), a style label's colour and a section's tile colour.
var colourKeys = map[string]bool{"fill": true, "border-color": true, "text-color": true, "edge-color": true, "line-color": true, "icon-color": true, "color": true, "sectionColor": true}

// UpgradeDesignerV4 is the step from designer/app/v3 to v4: both are on envelope/v3, and v4 adds the style property icon-color, optional, and moves the theme to Set B, so every v3 answer keeps its data and takes v4's form and contract.
// The limit: the step cannot tell a colour or look a design declared itself (its spec.colors and spec.styles) from a built-in name, so it renames both and keeps uses and declarations matched inside the answer; nw-designer project migrate, which reads each design whole, is the authority for a design's own names.
// A design file an answer carries is read twice: document is the file in the current form, moved here, and text is the file as it is on disk, which no step rewrites, as the file stays design/v3 until project migrate moves it.
// The design form inside the data (every design file an answer carries, and a Config's apiVersion) moves from design/v3 to design/v4, and the data changes where it names a colour or a look v4 dropped or reuses: a colour under a colour key, a colour of the colors map and a look in a style list or in a Config's styles take the name oldColour and oldLook give, so a v4 answer says only Set B.
func UpgradeDesignerV4(v3 []byte) ([]byte, error) {
	var doc map[string]any
	if err := decodeAsWritten(v3, &doc); err != nil {
		return nil, err
	}
	kind, _ := doc["kind"].(string)
	if doc["apiVersion"] != designerV3 {
		return nil, fmt.Errorf("not a designer/app/v3 answer: apiVersion is %q", doc["apiVersion"])
	}
	if err := Validate(DesignerSchema("v3", kind), v3); err != nil {
		return nil, fmt.Errorf("not a designer/app/v3 %s: %w", kind, err)
	}
	doc["data"] = swapForm(doc["data"], designFormV3, designFormV4)
	renameOld(doc["data"])
	if data, ok := doc["data"].(map[string]any); ok && kind == "Config" {
		if styles, ok := data["styles"].(map[string]any); ok {
			data["styles"] = renameKeys(styles, oldLook)
		}
	}
	doc["apiVersion"] = designerV4
	doc["source"].(map[string]any)["contract"] = "v4"
	return encodeChecked(doc, DesignerSchema("v4", kind))
}

// renameOld rewrites every old name in v, at any depth, a design file carried in an answer included: a colour held by a colour key, the keys of a colors map, and the looks listed under a styles key.
func renameOld(v any) {
	switch t := v.(type) {
	case map[string]any:
		renameDeclaredLooks(t)
		for k, x := range t {
			switch {
			case colourKeys[k] && isString(x):
				if to, old := oldColour[x.(string)]; old {
					t[k] = to
				}
			case k == "colors" && isMap(x):
				t[k] = renameKeys(x.(map[string]any), oldColour)
				renameOld(t[k])
			case k == "styles":
				t[k] = renameLooks(x)
				renameOld(t[k])
			default:
				renameOld(x)
			}
		}
	case []any:
		for _, x := range t {
			renameOld(x)
		}
	}
}

// renameDeclaredLooks renames the looks a Definitions file carried in an answer declares in spec.styles, and the names a written style lists, as renameKeys does a Config's styles, so its uses (renamed under their styles key) stay matched.
func renameDeclaredLooks(file map[string]any) {
	if file["kind"] != "Definitions" {
		return
	}
	spec, _ := file["spec"].(map[string]any)
	styles, ok := spec["styles"].(map[string]any)
	if !ok {
		return
	}
	for name, written := range styles {
		styles[name] = renameLooks(written)
	}
	spec["styles"] = renameKeys(styles, oldLook)
}

func isString(v any) bool { _, ok := v.(string); return ok }
func isMap(v any) bool    { _, ok := v.(map[string]any); return ok }

// renameLooks renames the looks in a style list or a lone style name; a map of properties, or a board's styles by view, is left to renameOld.
func renameLooks(v any) any {
	switch t := v.(type) {
	case string:
		if to, old := oldLook[t]; old {
			return to
		}
	case []any:
		for i, x := range t {
			if name, ok := x.(string); ok {
				if to, old := oldLook[name]; old {
					t[i] = to
				}
			}
		}
	}
	return v
}

// renameKeys gives m the names to gives its keys, all at once; a key that is already there under its new name keeps its own entry, as a design's own entry replaces a built-in one.
func renameKeys(m map[string]any, to map[string]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if _, moves := to[k]; !moves {
			out[k] = v
		}
	}
	// In name order, so two old names taking one new name always give it to the same entry.
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if name, moves := to[k]; moves {
			if _, taken := out[name]; !taken {
				out[name] = m[k]
			}
		}
	}
	return out
}

// mankitOf is the mankit versions whose answers each designer version gives, newest first: designer/app/v1 is on mankit/v1's envelope, designer/app/v2, v3 and v4 on envelope/v3 with mankit/v4's answers,
// designer/app/v5, v6 and v7 with mankit/v5's, or mankit/v4's where v5 has none, and designer/app/v8 and v9 with mankit/v6's ConfigList and the rest as v7 gives them.
var mankitOf = map[string][]string{"v1": {"v1"}, "v2": {"v4"}, "v3": {"v4"}, "v4": {"v4"}, "v5": {"v5", "v4"}, "v6": {"v5", "v4"}, "v7": {"v5", "v4"}, "v8": {"v6", "v5", "v4"}, "v9": {"v6", "v5", "v4"}}

const designerV5 = "naywee/designer/app/v5"

// UpgradeDesignerV5 is the step from designer/app/v4 to v5: both are on envelope/v3, so each answer keeps its data and takes v5's form and contract;
// every problem a v5 answer carries says its level, which a v4 problem never did: the step gives each one warning, as v4 never weighed a problem and none stopped its answer (v5 defs' level); a target it cannot know, so it adds none.
// mankit's own answers move to mankit/v5, a FeatureList, LicenseShow, LicenseList, License, ConfigList or LocationList by UpgradeMankitV5's step, the rest as mankit/v4 gives them (v5 has none of its own).
// v5 came so Designer could list a pro feature, such as the page's console (owner, 18 Dec 2026): a pro tier is mankit/v5's alone.
func UpgradeDesignerV5(v4 []byte) ([]byte, error) {
	var doc map[string]any
	if err := decodeAsWritten(v4, &doc); err != nil {
		return nil, err
	}
	kind, _ := doc["kind"].(string)
	if doc["apiVersion"] != designerV4 {
		return nil, fmt.Errorf("not a designer/app/v4 answer: apiVersion is %q", doc["apiVersion"])
	}
	if err := Validate(DesignerSchema("v4", kind), v4); err != nil {
		return nil, fmt.Errorf("not a designer/app/v4 %s: %w", kind, err)
	}
	if mankitAnswerIn("v5", kind) && mankitAnswerIn("v4", kind) {
		moved, err := UpgradeMankitV5(v4)
		if err != nil {
			return nil, err
		}
		doc = nil
		if err := decodeAsWritten(moved, &doc); err != nil {
			return nil, err
		}
	}
	doc["apiVersion"] = designerV5
	source, ok := doc["source"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("a designer/app/v4 %s has no source", kind)
	}
	source["contract"] = "v5"
	if data, ok := doc["data"].(map[string]any); ok {
		paths, err := problemListsIn(kind)
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			weighAsWarning(data, path)
		}
	}
	return encodeChecked(doc, DesignerSchema("v5", kind))
}

const designerV6 = "naywee/designer/app/v6"

// builtInUnit is the spacing unit a design that sets none is laid out in, in pixels, and builtInAir the step base-box gives every box's margin and the built-in group rule a group's padding (designer/v6 defs spacingUnit and spaceStep, where both are written; normal is half a unit).
const (
	builtInUnit = 42
	builtInAir  = "normal"
	noAir       = "none"
)

// oldDials is the spacing dials designer/app/v5 has that v6 does not, as margin and padding took them (designer/v6 defs boardResolved).
var oldDials = []string{"members", "groups", "components"}

// UpgradeDesignerV6 is the step from designer/app/v5 to v6: both are on envelope/v3 with mankit/v5's answers, so each answer keeps its data and takes v6's form and contract.
// The design form inside the data (every design file an answer carries, and a Config's apiVersion) moves from design/v4 to design/v5; text, the file as it is on disk, stays as it is until nw-designer project migrate moves it.
// v6 names looks, not styles: a Config's rules give then.looks where v5 gave then.styles, each item kept as written.
// v6 adds the air around and inside a box: a Board's resolved spacing drops the dials members, groups and components, the Board and a Config's settings give the built-in spacing unit, and every box style, a Board's and a Config's kind styles, takes the built-in air: margin normal, and padding normal for a group and none for any other box, with a Board box's air in pixels.
// The limit: the step cannot see a design's own rules, nor how its old dials would round to steps, so it gives every answer the built-in air and unit; nw-designer project migrate, which reads each design whole and moves its dials to rules, is the authority for a design's own air.
func UpgradeDesignerV6(v5 []byte) ([]byte, error) {
	var doc map[string]any
	if err := decodeAsWritten(v5, &doc); err != nil {
		return nil, err
	}
	kind, _ := doc["kind"].(string)
	if doc["apiVersion"] != designerV5 {
		return nil, fmt.Errorf("not a designer/app/v5 answer: apiVersion is %q", doc["apiVersion"])
	}
	if err := Validate(DesignerSchema("v5", kind), v5); err != nil {
		return nil, fmt.Errorf("not a designer/app/v5 %s: %w", kind, err)
	}
	doc["data"] = swapForm(doc["data"], designFormV4, designFormV5)
	doc["apiVersion"] = designerV6
	source, ok := doc["source"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("a designer/app/v5 %s has no source", kind)
	}
	source["contract"] = "v6"
	if data, ok := doc["data"].(map[string]any); ok {
		switch kind {
		case "Board":
			upBoardAir(data)
		case "Config":
			upConfigAir(data)
			upConfigLooks(data)
		}
	}
	return encodeChecked(doc, DesignerSchema("v6", kind))
}

const designerV7 = "naywee/designer/app/v7"

// UpgradeDesignerV7 is the step from designer/app/v6 to v7: both are on envelope/v3 with mankit/v5's answers and on the design form design/v5, so each answer keeps its data and takes v7's form and contract.
// v7 adds only optional fields (animate, the resolved animation, a Config look's name, a Link's type) and new kinds (LookList, Look, LookDraft, RuleTry, the Animation file), events and the upgrade route's body (project-upgrade-report, project-migrate-step), none of which a v6 answer says, so the step adds nothing; v6's pulse stays as written, as nw-designer project migrate rewrites it.
func UpgradeDesignerV7(v6 []byte) ([]byte, error) {
	var doc map[string]any
	if err := decodeAsWritten(v6, &doc); err != nil {
		return nil, err
	}
	kind, _ := doc["kind"].(string)
	if doc["apiVersion"] != designerV6 {
		return nil, fmt.Errorf("not a designer/app/v6 answer: apiVersion is %q", doc["apiVersion"])
	}
	if err := Validate(DesignerSchema("v6", kind), v6); err != nil {
		return nil, fmt.Errorf("not a designer/app/v6 %s: %w", kind, err)
	}
	doc["apiVersion"] = designerV7
	source, ok := doc["source"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("a designer/app/v6 %s has no source", kind)
	}
	source["contract"] = "v7"
	return encodeChecked(doc, DesignerSchema("v7", kind))
}

const designerV8 = "naywee/designer/app/v8"

// UpgradeDesignerV8 is the step from designer/app/v7 to v8: v8 is v7 written after CT-RULE-7, each optional field saying what a reader uses when it is missing, so each answer keeps its data and takes v8's form and contract.
// Designer's own answers move from envelope/v3 to envelope/v4, so each Problem in errors becomes problem/v3; mankit's ConfigList moves to mankit/v6 by UpgradeMankitV6's step, and mankit's other answers stay as v7 gives them, on envelope/v3.
// The design form inside the data (every design file an answer carries, and a Config's apiVersion) moves from design/v5 to design/v6; text, the file as it is on disk, stays as it is until nw-designer project migrate moves it with reader.UpgradeDesignFileV6Folded.
// The one default v8 changes is an untyped Link's type, about at a finding (link-type-by-ends, defs link.type). The limit: an answer's Link holds no from, and the step cannot see a design's features.edges, so it cannot write out the type a v7 label gave; a Link the step moves keeps no type, as written. The file step, which reads the design whole, writes it out.
// A look's mark (v8 defs originMark) says overridden where v7 said custom, replaces built-in, so the step writes each LookList row's, a Look's and a LookDraft's look's mark anew.
// A v8 look says nothing about motion (D671, D672): the step drops pulse and animate from a look's properties (a Config's styles, a Look's and a LookDraft's look, own and resolved), and rest from each resolved animation (a Board's and a LookDraft's drawn styles, a Config's kindStyles). A resolved animation of kind idle, flow or dot goes whole, as idle already means still and flow and dot are no motion until the Flow redesign (D679, D712). These answers are views a v8 Designer works out again, so nothing is lost; the files are moved by nw-designer project migrate. A v8 thing moves only by naming an animation, so the step also drops pulse from every inline style (a rule's then.looks, a thing's ui-design.styles, a board overlay) and from a box style, and writes no animation in its place (D709, D736). The step moves nothing else.
func UpgradeDesignerV8(v7 []byte) ([]byte, error) {
	var doc map[string]any
	if err := decodeAsWritten(v7, &doc); err != nil {
		return nil, err
	}
	kind, _ := doc["kind"].(string)
	if doc["apiVersion"] != designerV7 {
		return nil, fmt.Errorf("not a designer/app/v7 answer: apiVersion is %q", doc["apiVersion"])
	}
	if err := Validate(DesignerSchema("v7", kind), v7); err != nil {
		return nil, fmt.Errorf("not a designer/app/v7 %s: %w", kind, err)
	}
	switch {
	case mankitAnswerIn("v6", kind):
		moved, err := UpgradeMankitV6(v7)
		if err != nil {
			return nil, err
		}
		doc = nil
		if err := decodeAsWritten(moved, &doc); err != nil {
			return nil, err
		}
	case !mankitAnswerIn("v5", kind) && !mankitAnswerIn("v4", kind):
		errs, _ := doc["errors"].([]any)
		for _, p := range errs {
			if problem, ok := p.(map[string]any); ok {
				problem["apiVersion"] = problemV3
			}
		}
		doc["data"] = swapForm(doc["data"], problemV2, problemV3)
	}
	doc["data"] = swapForm(doc["data"], designFormV5, designFormV6)
	upLookMarks(kind, doc["data"])
	upLookMotion(kind, doc["data"])
	upInlinePulse(kind, doc["data"])
	doc["apiVersion"] = designerV8
	source, ok := doc["source"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("a designer/app/v7 %s has no source", kind)
	}
	source["contract"] = "v8"
	return encodeChecked(doc, DesignerSchema("v8", kind))
}

const designerV9 = "naywee/designer/app/v9"

// UpgradeDesignerV9 is the step from designer/app/v8 to v9: each answer keeps its data and takes v9's form and contract, and the design form inside it moves from design/v6 to design/v7, which adds only optional fields (metadata created and changed, a new event type).
// The rules an answer carries move to rule-kit/v3's given, when and then by the design's 7.3 table (DesignerRulesV9): a Config's rules in use, and the rules of each definitions.yml an answer carries whole. A finding's linkedBy reads about links only (7.3), so the step must know which kinds are findings: a Config says it in its kinds (finding); in another answer each carried definitions.yml says it with its kinds and designer/v8's built-in kinds (definitionsFindingsV8), such as the Blocker of the rule blocker-linked migrate writes into every design. A linkedBy kind neither says is refused (linked_kind).
// A look's mark, a style's parts and ruleLook, and a look with no motion beside its own animation file are v8's in v9, so the step keeps them as written; so are a Look's givenBy and a LookDraft's contrast (#368), and a thing's own ui-design.animation and a rule's then.animation (#370), which stays then.animation, the key rule-kit/v3 writes (D763).
// A rule the table cannot move refuses the answer with a RuleRefused, its code one of designerRuleV9Codes; text, the file as it is on disk, stays as it is until nw-designer project migrate moves it with reader.UpgradeDesignFileV7.
func UpgradeDesignerV9(v8 []byte) ([]byte, error) {
	var doc map[string]any
	if err := decodeAsWritten(v8, &doc); err != nil {
		return nil, err
	}
	kind, _ := doc["kind"].(string)
	if doc["apiVersion"] != designerV8 {
		return nil, fmt.Errorf("not a designer/app/v8 answer: apiVersion is %q", doc["apiVersion"])
	}
	if err := Validate(DesignerSchema("v8", kind), v8); err != nil {
		return nil, fmt.Errorf("not a designer/app/v8 %s: %w", kind, err)
	}
	data, _ := doc["data"].(map[string]any)
	var isFinding func(string) (bool, bool)
	if kind == "Config" && data != nil {
		kinds, _ := data["kinds"].(map[string]any)
		isFinding = func(k string) (bool, bool) {
			resolved, ok := kinds[k].(map[string]any)
			finding, _ := resolved["finding"].(bool)
			return finding, ok
		}
		if rules, ok := data["rules"].([]any); ok {
			if err := DesignerRulesV9(rules, isFinding); err != nil {
				return nil, err
			}
		}
	}
	if err := carriedRulesV9(doc["data"], isFinding); err != nil {
		return nil, err
	}
	doc["data"] = swapForm(doc["data"], designFormV6, designFormV7)
	doc["apiVersion"] = designerV9
	source, ok := doc["source"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("a designer/app/v8 %s has no source", kind)
	}
	source["contract"] = "v9"
	return encodeChecked(doc, DesignerSchema("v9", kind))
}

// carriedRulesV9 moves the rules of every design/v6 definitions.yml inside v, as an answer carries a design's files whole; isFinding nil, each file's finding kinds are its own (definitionsFindingsV8).
func carriedRulesV9(v any, isFinding func(string) (bool, bool)) error {
	switch t := v.(type) {
	case map[string]any:
		if t["apiVersion"] == designFormV6 && t["kind"] == "Definitions" {
			if spec, ok := t["spec"].(map[string]any); ok {
				if rules, ok := spec["rules"].([]any); ok {
					find := isFinding
					if find == nil {
						find = definitionsFindingsV8(spec)
					}
					if err := DesignerRulesV9(rules, find); err != nil {
						return err
					}
				}
			}
		}
		for _, x := range t {
			if err := carriedRulesV9(x, isFinding); err != nil {
				return err
			}
		}
	case []any:
		for _, x := range t {
			if err := carriedRulesV9(x, isFinding); err != nil {
				return err
			}
		}
	}
	return nil
}

// definitionsFindingsV8 says which kinds are findings for the design whose definitions.yml spec is spec: a finding is a kind of the document class (designer/v8 defs, finding). A kind whose schema writes its class is that whole kind; one whose schema leaves it out amends the built-in kind of its name, as does a kind spec does not name, and designer/v8's built-in tables (builtins.json, class) give that kind's class. A kind that is neither is unknown.
func definitionsFindingsV8(spec map[string]any) func(string) (bool, bool) {
	schemas, _ := spec["schemas"].(map[string]any)
	return func(k string) (bool, bool) {
		if entry, ok := schemas[k].(map[string]any); ok {
			if class, ok := entry["class"].(string); ok {
				return class == "document", true
			}
		}
		class, ok := builtinClassesV8()[k]
		return class == "document", ok
	}
}

// builtinClassesV8 is the class of each of designer/v8's built-in kinds, from designer/v8/builtins.json. The file is embedded in FS, so a read or parse failure, or a missing class table, is a broken build, not a design's fault: it panics rather than leave every kind unknown.
var builtinClassesV8 = sync.OnceValue(func() map[string]string {
	text, err := FS.ReadFile("designer/v8/builtins.json")
	if err != nil {
		panic("contracts: embedded designer/v8/builtins.json: " + err.Error())
	}
	var tables struct {
		Class map[string]string `json:"class"`
	}
	if err := json.Unmarshal(text, &tables); err != nil {
		panic("contracts: embedded designer/v8/builtins.json: " + err.Error())
	}
	if len(tables.Class) == 0 {
		panic("contracts: embedded designer/v8/builtins.json: no class table")
	}
	return tables.Class
})

// upLookMarks writes v7's mark custom, replaces built-in as v8's overridden in each look a LookList, Look or LookDraft carries.
func upLookMarks(kind string, data any) {
	d, _ := data.(map[string]any)
	var looks []any
	switch kind {
	case "LookList":
		looks, _ = d["looks"].([]any)
	case "Look":
		looks = []any{d}
	case "LookDraft":
		looks = []any{d["look"]}
	}
	for _, l := range looks {
		if look, ok := l.(map[string]any); ok && look["mark"] == "custom, replaces built-in" {
			look["mark"] = "overridden"
		}
	}
}

// upLookMotion drops pulse and animate from each look's properties a Config, Look or LookDraft carries, and rest from each resolved animation of a Board's, a LookDraft's and a Config's styles, or the whole animation when its kind is idle, flow or dot.
func upLookMotion(kind string, data any) {
	d, _ := data.(map[string]any)
	dropMotion := func(v any) {
		if parts, ok := v.(map[string]any); ok {
			delete(parts, "pulse")
			delete(parts, "animate")
		}
	}
	dropRest := func(v any) {
		if style, ok := v.(map[string]any); ok {
			if animate, ok := style["animate"].(map[string]any); ok {
				switch animate["kind"] {
				case "idle", "flow", "dot":
					delete(style, "animate")
				default:
					delete(animate, "rest")
				}
			}
		}
	}
	dropDrawnRest := func(v any) {
		views, _ := v.(map[string]any)
		for _, things := range views {
			byID, _ := things.(map[string]any)
			for _, t := range byID {
				if element, ok := t.(map[string]any); ok {
					dropRest(element["style"])
				}
			}
		}
	}
	look := func(v any) {
		if l, ok := v.(map[string]any); ok {
			dropMotion(l["own"])
			dropMotion(l["resolved"])
		}
	}
	switch kind {
	case "Config":
		styles, _ := d["styles"].(map[string]any)
		for _, s := range styles {
			if style, ok := s.(map[string]any); ok {
				dropMotion(style["properties"])
			}
		}
		kindStyles, _ := d["kindStyles"].(map[string]any)
		for _, s := range kindStyles {
			dropRest(s)
		}
	case "Look":
		look(d)
	case "LookDraft":
		look(d["look"])
		dropDrawnRest(d["wears"])
	case "Board":
		dropDrawnRest(d["styles"])
	}
}

// upInlinePulse drops pulse from each inline style a v7 answer carries, as a v8 thing moves only by naming an animation (D709, D736): a rule's then.looks (a Config's rules and a carried definitions.yml's), a thing's own ui-design.styles (a carried design file's and each drawn style's own step), a drawn style's rule steps and overlays, and the box style itself (a Board's and a LookDraft's drawn styles, a Config's kindStyles). It writes no animation in its place: these answers are views a v8 Designer works out again.
func upInlinePulse(kind string, data any) {
	d, _ := data.(map[string]any)
	dropPulse := func(v any) {
		if style, ok := v.(map[string]any); ok {
			delete(style, "pulse")
		}
	}
	dropEach := func(v any) {
		if list, ok := v.([]any); ok {
			for _, item := range list {
				dropPulse(item)
			}
			return
		}
		dropPulse(v)
	}
	dropRules := func(v any) {
		rules, _ := v.([]any)
		for _, r := range rules {
			if rule, ok := r.(map[string]any); ok {
				if then, ok := rule["then"].(map[string]any); ok {
					dropEach(then["looks"])
				}
			}
		}
	}
	dropDrawn := func(v any) {
		views, _ := v.(map[string]any)
		for _, things := range views {
			byID, _ := things.(map[string]any)
			for _, t := range byID {
				element, ok := t.(map[string]any)
				if !ok {
					continue
				}
				dropPulse(element["style"])
				applied, _ := element["applied"].([]any)
				for _, a := range applied {
					if step, ok := a.(map[string]any); ok {
						dropEach(step["styles"])
					}
				}
				overlays, _ := element["rules"].([]any)
				for _, o := range overlays {
					if overlay, ok := o.(map[string]any); ok {
						dropPulse(overlay["style"])
					}
				}
			}
		}
	}
	var dropFiles func(v any)
	dropFiles = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			if t["apiVersion"] == designFormV6 {
				if spec, ok := t["spec"].(map[string]any); ok {
					if ui, ok := spec["ui-design"].(map[string]any); ok {
						dropEach(ui["styles"])
					}
					if t["kind"] == "Definitions" {
						dropRules(spec["rules"])
					}
				}
			}
			for _, x := range t {
				dropFiles(x)
			}
		case []any:
			for _, x := range t {
				dropFiles(x)
			}
		}
	}
	dropFiles(d)
	switch kind {
	case "Config":
		dropRules(d["rules"])
		kindStyles, _ := d["kindStyles"].(map[string]any)
		for _, s := range kindStyles {
			dropPulse(s)
		}
	case "LookDraft":
		dropDrawn(d["wears"])
	case "Board":
		dropDrawn(d["styles"])
	}
}

// upBoardAir drops a v5 Board's old dials, gives it the built-in unit, and gives each box in every view its built-in air, a group (by data.groups) its padding.
func upBoardAir(data map[string]any) {
	if resolved, ok := data["resolved"].(map[string]any); ok {
		if display, ok := resolved["display"].(map[string]any); ok {
			if spacing, ok := display["spacing"].(map[string]any); ok {
				for _, dial := range oldDials {
					delete(spacing, dial)
				}
			}
		}
	}
	data["spacingUnit"] = builtInUnit
	groups, _ := data["groups"].(map[string]any)
	views, _ := data["styles"].(map[string]any)
	for _, v := range views {
		things, _ := v.(map[string]any)
		for id, t := range things {
			element, ok := t.(map[string]any)
			if !ok {
				continue
			}
			style, ok := element["style"].(map[string]any)
			if !ok || !isBox(style) {
				continue
			}
			_, group := groups[id]
			giveAir(style, group)
			element["marginPx"] = airPx(style["margin"])
			element["paddingPx"] = airPx(style["padding"])
		}
	}
}

// upConfigAir gives a v5 Config's settings the built-in unit, said as built in, and each kind style its built-in air, kind Group its padding.
func upConfigAir(data map[string]any) {
	if settings, ok := data["settings"].(map[string]any); ok {
		settings["spacingUnit"] = builtInUnit
		if entries, ok := settings["entries"].(map[string]any); ok {
			entries["spacing-unit"] = "built-in"
		}
	}
	kinds, _ := data["kindStyles"].(map[string]any)
	for kind, s := range kinds {
		if style, ok := s.(map[string]any); ok {
			giveAir(style, kind == "Group")
		}
	}
}

// upConfigLooks moves each v5 Config rule's then.styles to then.looks (designer/v6 defs ruleThenWritten): each v5 style name is kept as written, a kebab word lookId takes; a design's own name is a custom look, which the step cannot give an id (nw-designer project migrate does), and a rule's own properties stay its own.
func upConfigLooks(data map[string]any) {
	rules, _ := data["rules"].([]any)
	for _, r := range rules {
		rule, _ := r.(map[string]any)
		then, _ := rule["then"].(map[string]any)
		if styles, ok := then["styles"]; ok {
			then["looks"] = styles
			delete(then, "styles")
		}
	}
}

// isBox reports whether a final style is a box's (designer/v4 defs boxStyle, which always has a fill) rather than a line's.
func isBox(style map[string]any) bool {
	_, ok := style["fill"]
	return ok
}

// giveAir writes the built-in margin and padding into a box style.
func giveAir(style map[string]any, group bool) {
	style["margin"] = builtInAir
	style["padding"] = noAir
	if group {
		style["padding"] = builtInAir
	}
}

// airPx is a built-in step in pixels at the built-in unit: normal is half a unit, none nothing (designer/v6 defs spaceStep).
func airPx(step any) float64 {
	if step == builtInAir {
		return builtInUnit / 2
	}
	return 0
}

// problemListsIn is where in its data a designer/app/v5 answer of kind keeps lists of problems that carry a level (designer/v5 defs' problem and boardProblem), found by reading the kind's schema, so the schemas are the one place that says it. Each path names the keys from the answer's data to a list.
func problemListsIn(kind string) ([][]string, error) {
	idx, err := index()
	if err != nil {
		return nil, err
	}
	f, ok := idx.byPath[DesignerSchema("v5", kind)]
	if !ok {
		return nil, fmt.Errorf("no schema %s in contracts", DesignerSchema("v5", kind))
	}
	doc, err := f.doc()
	if err != nil {
		return nil, err
	}
	var found [][]string
	if err := walkProblemLists(f, doc, nil, map[string]bool{}, &found); err != nil {
		return nil, err
	}
	// The envelope's data holds the answer; the paths run from it.
	var inData [][]string
	for _, path := range found {
		if len(path) > 0 && path[0] == "data" {
			inData = append(inData, path[1:])
		}
	}
	return inData, nil
}

// refTarget is the file and JSON pointer a $ref in file f names.
func refTarget(f *indexedSchema, ref string) (*indexedSchema, string, error) {
	base, err := url.Parse(f.id)
	if err != nil {
		return nil, "", err
	}
	r, err := url.Parse(ref)
	if err != nil {
		return nil, "", err
	}
	u := base.ResolveReference(r)
	pointer := u.Fragment
	u.Fragment, u.RawFragment = "", ""
	target, err := locate(u.String())
	return target, pointer, err
}

// walkProblemLists adds to found the path of each array whose items are a v5 problem, following node, a schema in file f, through these shapes only: $ref, allOf, properties, and items with a $ref. A list in any other shape, such as under oneOf, is not found; TestProblemListsInV5 fails when a kind refers to a problem and the walk finds none.
func walkProblemLists(f *indexedSchema, node any, path []string, seen map[string]bool, found *[][]string) error {
	n, ok := node.(map[string]any)
	if !ok {
		return nil
	}
	if ref, ok := n["$ref"].(string); ok {
		target, pointer, err := refTarget(f, ref)
		if err != nil {
			return err
		}
		key := strings.Join(path, "/") + "|" + target.id + "#" + pointer
		if !seen[key] {
			seen[key] = true
			doc, err := target.doc()
			if err != nil {
				return err
			}
			next, err := point(doc, pointer)
			if err != nil {
				return err
			}
			if err := walkProblemLists(target, next, path, seen, found); err != nil {
				return err
			}
		}
	}
	if all, ok := n["allOf"].([]any); ok {
		for _, part := range all {
			if err := walkProblemLists(f, part, path, seen, found); err != nil {
				return err
			}
		}
	}
	if props, ok := n["properties"].(map[string]any); ok {
		for key, prop := range props {
			if err := walkProblemLists(f, prop, append(append([]string{}, path...), key), seen, found); err != nil {
				return err
			}
		}
	}
	if items, ok := n["items"].(map[string]any); ok {
		if ref, ok := items["$ref"].(string); ok {
			target, pointer, err := refTarget(f, ref)
			if err != nil {
				return err
			}
			if target.path == "designer/v5/defs.schema.json" && (pointer == "/$defs/problem" || pointer == "/$defs/boardProblem") {
				*found = append(*found, path)
			}
		}
	}
	return nil
}

// weighAsWarning gives each problem in the list at path the level warning.
func weighAsWarning(data map[string]any, path []string) {
	var at any = data
	for _, key := range path {
		m, ok := at.(map[string]any)
		if !ok {
			return
		}
		at = m[key]
	}
	list, _ := at.([]any)
	for _, p := range list {
		if problem, ok := p.(map[string]any); ok {
			problem["level"] = "warning"
		}
	}
}

// DesignerSchema is the schema of a designer answer kind: designer's own, or for an answer mankit gives every app mankit's, of the newest mankit version the designer version takes it from.
func DesignerSchema(version, kind string) string {
	own := "designer/" + version + "/" + schemaFile(kind)
	if inFS(own) {
		return own
	}
	for _, m := range mankitOf[version] {
		if mankitAnswerIn(m, kind) {
			return MankitSchema(m, kind)
		}
	}
	return own
}

// mankitAnswer is whether kind is an answer mankit gives every app: mankit/v2 holds only the answers, so it alone is the list.
func mankitAnswer(kind string) bool {
	return inFS(MankitSchema("v2", kind))
}

// mankitAnswerIn is whether mankit version m gives kind as an answer every app gives: listed in mankit/v2 (mankitAnswer), or a mankit/v3 answer on the envelope, as mankit/v3 also holds files such as the license file.
func mankitAnswerIn(m, kind string) bool {
	if !inFS(MankitSchema(m, kind)) {
		return false
	}
	if mankitAnswer(kind) {
		return true
	}
	raw, err := fs.ReadFile(FS, MankitSchema(m, kind))
	if err != nil {
		return false
	}
	var schema struct {
		AllOf []struct {
			Ref string `json:"$ref"`
		} `json:"allOf"`
	}
	return json.Unmarshal(raw, &schema) == nil && len(schema.AllOf) > 0 && strings.Contains(schema.AllOf[0].Ref, "/envelope/")
}

// MankitSchema is the schema of an answer kind mankit gives every app.
func MankitSchema(version, kind string) string {
	return "mankit/" + version + "/" + schemaFile(kind)
}

// schemaFile is a kind's schema file, named in kebab case like the kind.
func schemaFile(kind string) string {
	var b strings.Builder
	for i, r := range kind {
		if unicode.IsUpper(r) && i > 0 {
			b.WriteByte('-')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String() + schemaSuffix
}

func inFS(path string) bool {
	_, err := fs.Stat(FS, path)
	return err == nil
}

// decodeAsWritten reads b into v with each number a json.Number, so a step writes 7.0 and a whole number past 2^53 back as written, and the file says the same after its upgrade.
// Like json.Unmarshal it refuses data after the value, and an empty or cut input gets json.Unmarshal's text.
func decodeAsWritten(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return errors.New("unexpected end of JSON input")
		}
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("invalid character after top-level value")
	}
	return nil
}

// encodeChecked writes doc as the steps write every answer, and checks it meets schema, so a step never hands on an answer its version refuses.
func encodeChecked(doc any, schema string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := Validate(schema, buf.Bytes()); err != nil {
		return nil, fmt.Errorf("the step does not give a %s answer: %w", schema, err)
	}
	return buf.Bytes(), nil
}

// The B6 forms: each released elderlygate form and its naywee next version, the same shape under the org word naywee (CT-RULE-1).
const (
	problemV2  = "naywee/contracts/problem/v2"
	problemV3  = "naywee/contracts/problem/v3"
	questionV1 = "elderlygate/contracts/question/v1"
	questionV2 = "naywee/contracts/question/v2"
	versionV1  = "elderlygate/contracts/version/v1"
	versionV2  = "naywee/contracts/version/v2"
	formsV1    = "elderlygate/contracts/app/v1"
	formsV2    = "naywee/contracts/forms/v2"
	formsV3    = "naywee/contracts/forms/v3"
)

// mankitFileV2 is the naywee next version of each mankit file form private to one app, and mankitFileHome the schema set its released kinds are in. The queue's files and the store's unfinished mark are shared by app versions in a served folder, so they keep their released forms (ADR-S15) and have no step.
var (
	mankitFileV2 = map[string]string{
		"elderlygate/mankit/server/v1": "naywee/mankit/server/v2",
		"elderlygate/mankit/store/v1":  "naywee/mankit/store/v2",
		"elderlygate/mankit/trial/v1":  "naywee/mankit/trial/v2",
	}
	mankitFileHome = map[string]string{"Server": "v1", "StoreJournal": "v1", "StoreJournalChange": "v1", "TrialStarted": "v3"}
)

// UpgradeEnvelopeV3 is the step from envelope/v2 to envelope/v3: each Problem in errors becomes problem/v2, the same Problem under naywee. The app's own apiVersion, kind, source and data are untouched: they name its contract, not the envelope.
func UpgradeEnvelopeV3(v2 []byte) ([]byte, error) {
	if err := Validate("envelope/v2/envelope.schema.json", v2); err != nil {
		return nil, fmt.Errorf("not an envelope/v2 answer: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v2, &doc); err != nil {
		return nil, err
	}
	for _, p := range doc["errors"].([]any) {
		p.(map[string]any)["apiVersion"] = problemV2
	}
	return encodeChecked(doc, "envelope/v3/envelope.schema.json")
}

// UpgradeEnvelopeV4 is the step from envelope/v3 to envelope/v4: v4 is v3 written after CT-RULE-7, every field of its own required, so no default changes; each Problem in errors becomes problem/v3, problem/v2 with its markers. The app's own apiVersion, kind, source and data are untouched: they name its contract, not the envelope.
func UpgradeEnvelopeV4(v3 []byte) ([]byte, error) {
	if err := Validate("envelope/v3/envelope.schema.json", v3); err != nil {
		return nil, fmt.Errorf("not an envelope/v3 answer: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v3, &doc); err != nil {
		return nil, err
	}
	for _, p := range doc["errors"].([]any) {
		p.(map[string]any)["apiVersion"] = problemV3
	}
	return encodeChecked(doc, "envelope/v4/envelope.schema.json")
}

// UpgradeProblem is the step from problem/v1 to problem/v2 for a Problem on its own: only its apiVersion changes.
func UpgradeProblem(v1 []byte) ([]byte, error) {
	if err := Validate("problem/v1/problem.schema.json", v1); err != nil {
		return nil, fmt.Errorf("not a problem/v1 Problem: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v1, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = problemV2
	return encodeChecked(doc, "problem/v2/problem.schema.json")
}

// UpgradeEvent is the step from event/v1 to event/v2: the event is the same, as event/v2 only adds who caused it (actor, actorsource), which an event/v1 event never said, so the step leaves them out.
func UpgradeEvent(v1 []byte) ([]byte, error) {
	if err := Validate("event/v1/event.schema.json", v1); err != nil {
		return nil, fmt.Errorf("not an event/v1 event: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v1, &doc); err != nil {
		return nil, err
	}
	return encodeChecked(doc, "event/v2/event.schema.json")
}

// UpgradeProblemV3 is the step from problem/v2 to problem/v3 for a Problem on its own: only its apiVersion changes, as v3's title, reason, at and a place's fields each read as none when missing, as v2's readers read them.
func UpgradeProblemV3(v2 []byte) ([]byte, error) {
	if err := Validate("problem/v2/problem.schema.json", v2); err != nil {
		return nil, fmt.Errorf("not a problem/v2 Problem: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v2, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = problemV3
	return encodeChecked(doc, "problem/v3/problem.schema.json")
}

// UpgradeEventV3 is the step from event/v2 to event/v3: v3 is v2 with CT-RULE-7's markers, and its optional tracestate, actor and actorsource each read as none when missing, as v2's readers read them, so the event stays as it is.
func UpgradeEventV3(v2 []byte) ([]byte, error) {
	if err := Validate("event/v2/event.schema.json", v2); err != nil {
		return nil, fmt.Errorf("not an event/v2 event: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v2, &doc); err != nil {
		return nil, err
	}
	return encodeChecked(doc, "event/v3/event.schema.json")
}

// UpgradeQuestion is the step from question/v1, on envelope/v1 or v2, to question/v2 on envelope/v3: the envelope steps, then the question's own form. The data is the same in both.
func UpgradeQuestion(v1 []byte) ([]byte, error) {
	return upContractsAnswer(v1, "question/v1/question.schema.json", questionV1, questionV2, "question/v2/question.schema.json")
}

// UpgradeVersion is the step from version/v1, on envelope/v1, to version/v2 on envelope/v3: ran becomes source, then the version answer's own form. The data is the same in both.
func UpgradeVersion(v1 []byte) ([]byte, error) {
	return upContractsAnswer(v1, "version/v1/version.schema.json", versionV1, versionV2, "version/v2/version.schema.json")
}

// upContractsAnswer moves one of contracts' shared answers from its v1 schema, on any envelope before v3, to v2 on envelope/v3.
func upContractsAnswer(v1 []byte, fromSchema, fromForm, toForm, toSchema string) ([]byte, error) {
	if err := Validate(fromSchema, v1); err != nil {
		return nil, fmt.Errorf("not a %s answer: %w", fromForm, err)
	}
	var head struct {
		Ran json.RawMessage `json:"ran"`
	}
	if err := json.Unmarshal(v1, &head); err != nil {
		return nil, err
	}
	up := v1
	var err error
	if head.Ran != nil {
		if up, err = UpgradeEnvelope(up); err != nil {
			return nil, err
		}
	}
	if up, err = UpgradeEnvelopeV3(up); err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := decodeAsWritten(up, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = toForm
	return encodeChecked(doc, toSchema)
}

// UpgradeMankitV4 is the step to mankit/v4 for an answer mankit gives every app on envelope/v2 (mankit/v3's, or mankit/v2's where v3 has none): the envelope step to v3; a ServerList's records, as it holds the files themselves, take their naywee form. The app's own apiVersion and contract are untouched, as with UpgradeMankit.
func UpgradeMankitV4(older []byte) ([]byte, error) {
	var head struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(older, &head); err != nil {
		return nil, err
	}
	from := MankitV3Schema(head.Kind)
	if from == "" || !mankitAnswerIn("v4", head.Kind) {
		return nil, fmt.Errorf("not an answer mankit gives every app on envelope/v2: kind %q", head.Kind)
	}
	if err := Validate(from, older); err != nil {
		return nil, fmt.Errorf("not a %s: %w", from, err)
	}
	var body struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(older, &body); err != nil {
		return nil, err
	}
	if offByEnv(body.Data) {
		return nil, errOffByEnv(head.Kind)
	}
	up, err := UpgradeEnvelopeV3(older)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := decodeAsWritten(up, &doc); err != nil {
		return nil, err
	}
	doc["data"] = swapForms(doc["data"], mankitFileV2)
	if head.Kind == "Link" {
		if doc["data"], err = pageLinks(doc["data"]); err != nil {
			return nil, err
		}
	}
	return encodeChecked(doc, MankitSchema("v4", head.Kind))
}

// MankitV3Schema is the schema of a mankit answer kind on envelope/v2: mankit/v3's, or mankit/v2's where v3 has none; empty when neither has it.
func MankitV3Schema(kind string) string {
	for _, m := range []string{"v3", "v2"} {
		if mankitAnswerIn(m, kind) {
			return MankitSchema(m, kind)
		}
	}
	return ""
}

// pageLinks is a Link's v4 data for an older one's {url}: the page, which the older answer held alone, signed in through its link. A link over http to another machine is refused, as its token would travel unencrypted, which v4 does not allow.
func pageLinks(data any) (any, error) {
	older, ok := data.(map[string]any)
	if !ok {
		return data, nil
	}
	link, _ := older["url"].(string)
	if u, err := url.Parse(link); err == nil && u.Scheme == "http" {
		switch u.Hostname() {
		case "127.0.0.1", "localhost", "::1":
		default:
			return nil, fmt.Errorf("a link over http to %s has no v4 form: its token would travel unencrypted, which v4 refuses; v4 takes https, or http only for 127.0.0.1, localhost or [::1]", u.Hostname())
		}
	}
	return map[string]any{"links": []any{map[string]any{"name": "page", "url": link, "signIn": map[string]any{"how": "link"}}}}, nil
}

// UpgradeMankitFile is the step from a released mankit file form private to one app to its naywee next version (mankit/v4): a server record, a store journal's lines and the trial note keep their shape and take their new apiVersion.
func UpgradeMankitFile(v1 []byte) ([]byte, error) {
	var head struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
	}
	if err := json.Unmarshal(v1, &head); err != nil {
		return nil, err
	}
	next, ok := mankitFileV2[head.APIVersion]
	home := mankitFileHome[head.Kind]
	if !ok || home == "" {
		return nil, fmt.Errorf("not a released mankit file form: %s %s", head.APIVersion, head.Kind)
	}
	if err := Validate(MankitSchema(home, head.Kind), v1); err != nil {
		return nil, fmt.Errorf("not a %s %s: %w", head.APIVersion, head.Kind, err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v1, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = next
	return encodeChecked(doc, MankitSchema("v4", head.Kind))
}

// MankitFileSchema is the schema of a released mankit file kind, in the set it was released in; empty for any other kind.
func MankitFileSchema(kind string) string {
	if home := mankitFileHome[kind]; home != "" {
		return MankitSchema(home, kind)
	}
	return ""
}

// UpgradeLicenseFile is the step from a license file of elderlygate/mankit/license/v2 to naywee/mankit/license/v3: the same shape under naywee, so only its apiVersion changes. The signature covers the payload alone, so the file still checks against the same key. mankit reads a v2 file as it is (mankit/v4 license-file says why).
func UpgradeLicenseFile(v2 []byte) ([]byte, error) {
	if err := Validate("mankit/v3/license-file.schema.json", v2); err != nil {
		return nil, fmt.Errorf("not an elderlygate/mankit/license/v2 file: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v2, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = licenseFileV3
	return encodeChecked(doc, "mankit/v4/license-file.schema.json")
}

// UpgradeMankitV5 is the step from mankit/v4 to mankit/v5 for an answer mankit/v5 holds (FeatureList, LicenseShow, LicenseList, License, ConfigList, LocationList): v5 only adds the tier pro, a license row's products, a config row's source and a place's used and cap sizes, so a v4 answer keeps its data, a license row stays without products as v4 never gave them, a LicenseShow's counts take pro, 0 as v4 has no pro feature, and a ConfigList row's source is file when the file sets it, else default, as v4 read no flag or variable, and a secret v4 showed as <hidden> is redacted, its value left out. A LocationList keeps its rows as they are, with no sizes, as v4 measured none. Every other kind stays mankit/v4's and is refused. The app's own apiVersion and contract are untouched, as with UpgradeMankit.
func UpgradeMankitV5(v4 []byte) ([]byte, error) {
	var head struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(v4, &head); err != nil {
		return nil, err
	}
	if !mankitAnswerIn("v5", head.Kind) || !mankitAnswerIn("v4", head.Kind) {
		return nil, fmt.Errorf("no mankit/v5 answer: kind %q is not an answer mankit/v5 changes", head.Kind)
	}
	if err := Validate(MankitSchema("v4", head.Kind), v4); err != nil {
		return nil, fmt.Errorf("not a mankit/v4 %s: %w", head.Kind, err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v4, &doc); err != nil {
		return nil, err
	}
	if data, ok := doc["data"].(map[string]any); ok && head.Kind == "LicenseShow" {
		data["counts"].(map[string]any)["pro"] = 0
	}
	if data, ok := doc["data"].(map[string]any); ok && head.Kind == "ConfigList" {
		for _, row := range data["rows"].([]any) {
			r := row.(map[string]any)
			r["source"] = "default"
			if r["set"] == true {
				r["source"] = "file"
			}
			// v5 hides a secret as the diagnostics report does, by leaving its value out, never as <hidden>.
			r["redacted"] = r["value"] == "<hidden>"
			if r["redacted"] == true {
				delete(r, "value")
			}
		}
	}
	return encodeChecked(doc, MankitSchema("v5", head.Kind))
}

// UpgradeMankitV6 is the step from mankit/v5 to mankit/v6 for an answer mankit/v6 holds (ConfigList): v6 only adds a config row's optional group and isDefault, which v5 never gave and only mankit works out, so a v5 ConfigList keeps its data and rows, each with no group written and no isDefault, which reads as the opposite of the row's set (is-default-from-set). Every other kind stays mankit/v5's, or mankit/v4's where v5 has none, and is refused. The app's own apiVersion and contract are untouched, as with UpgradeMankit.
func UpgradeMankitV6(v5 []byte) ([]byte, error) {
	var head struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(v5, &head); err != nil {
		return nil, err
	}
	if !mankitAnswerIn("v6", head.Kind) || !mankitAnswerIn("v5", head.Kind) {
		return nil, fmt.Errorf("no mankit/v6 answer: kind %q is not an answer mankit/v6 changes", head.Kind)
	}
	if err := Validate(MankitSchema("v5", head.Kind), v5); err != nil {
		return nil, fmt.Errorf("not a mankit/v5 %s: %w", head.Kind, err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v5, &doc); err != nil {
		return nil, err
	}
	return encodeChecked(doc, MankitSchema("v6", head.Kind))
}

// UpgradeMankitV7 is the step to mankit/v7 for an answer mankit/v7 holds, from the version before that holds it: a mankit/v6 ConfigList; a mankit/v5 FeatureList, LicenseShow, LicenseList, License, LocationList or NoticeList; or a mankit/v4 CommandList, ConfirmList, ConfigFile, DocumentSchema, DocumentCheck, CommandSchema, Help, QueueSettings, ServerList, StoppedList, Link, StoreUnfinishedList or StoreUnfinishedCleared, whose mankit/v4 schema is the one mankit/v4 names (a CommandList's is commands.schema.json, after its route). v7 is that answer written after CT-RULE-7, each optional field saying what a reader uses when it is missing, each value the one mankit's own code reads, so no default changes and the data stays as it is. v7's answers are on envelope/v4, so each Problem in errors becomes problem/v3, as UpgradeEnvelopeV4 moves it. A v5 ConfigList is a v6 one, as v6 only adds a row's optional group and isDefault: a v5 row has neither, so no group is written and isDefault reads as the opposite of the row's set (is-default-from-set), and it moves the same way; every other kind stays mankit/v5's, or mankit/v4's where v5 has none, such as FileSchema, FileCheck and QueueList, and is refused. The app's own apiVersion and contract are untouched, as with UpgradeMankit.
func UpgradeMankitV7(old []byte) ([]byte, error) {
	var head struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(old, &head); err != nil {
		return nil, err
	}
	from, schema := "v4", MankitSchema("v4", head.Kind)
	if head.Kind == "CommandList" {
		schema = "mankit/v4/commands.schema.json"
	}
	for _, m := range []string{"v6", "v5"} {
		if mankitAnswerIn(m, head.Kind) {
			from, schema = m, MankitSchema(m, head.Kind)
			break
		}
	}
	if !mankitAnswerIn("v7", head.Kind) || !inFS(schema) {
		return nil, fmt.Errorf("no mankit/v7 answer: kind %q is not an answer mankit/v7 changes", head.Kind)
	}
	if err := Validate(schema, old); err != nil {
		return nil, fmt.Errorf("not a mankit/%s %s: %w", from, head.Kind, err)
	}
	moved, err := UpgradeEnvelopeV4(old)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := decodeAsWritten(moved, &doc); err != nil {
		return nil, err
	}
	return encodeChecked(doc, MankitSchema("v7", head.Kind))
}

// licenseFileV3 is the license file's naywee form (mankit/v4 license-file).
const licenseFileV3 = "naywee/mankit/license/v3"

// UpgradeLicensePayload is the step from the payload of a naywee/mankit/license/v3 file (mankit/v3 license-payload) to license/v4's (mankit/v5 license-payload): each product's feature list becomes its features, with no tier, so it opens the same features. A new payload needs a new signature, so it moves a payload for nw-licenser to sign again, never a signed file.
func UpgradeLicensePayload(v3 []byte) ([]byte, error) {
	if err := Validate("mankit/v3/license-payload.schema.json", v3); err != nil {
		return nil, fmt.Errorf("not a license/v3 payload: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v3, &doc); err != nil {
		return nil, err
	}
	products := doc["products"].(map[string]any)
	for product, features := range products {
		products[product] = map[string]any{"features": features}
	}
	return encodeChecked(doc, "mankit/v5/license-payload.schema.json")
}

// UpgradeForms is the step from the apiVersion forms table apiversion/v1 to v2: its own apiVersion takes naywee; every row is the same but for hubman's upgrade command, left out.
func UpgradeForms(v1 []byte) ([]byte, error) {
	if err := Validate("apiversion/v1/forms.schema.json", v1); err != nil {
		return nil, fmt.Errorf("not an apiversion/v1 table: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v1, &doc); err != nil {
		return nil, err
	}
	if doc["apiVersion"] != formsV1 {
		return nil, fmt.Errorf("not an apiversion/v1 table: apiVersion is %q", doc["apiVersion"])
	}
	doc["apiVersion"] = formsV2
	// v1 names hubman's command; v2 names the app's own, which only the app knows, so the step leaves it out.
	if rows, ok := doc["forms"].([]any); ok {
		for _, r := range rows {
			if row, ok := r.(map[string]any); ok {
				if up, ok := row["upgrade"].(string); ok && strings.HasPrefix(up, "hubman ") {
					delete(row, "upgrade")
				}
			}
		}
	}
	return encodeChecked(doc, "apiversion/v2/forms.schema.json")
}

// UpgradeFormsV3 is the step from the apiVersion forms table apiversion/v2 to v3: its own apiVersion takes forms/v3; every row is the same, as v3 only marks a row's old and upgrade as none when missing (CT-RULE-7), which is how v2's readers read them.
func UpgradeFormsV3(v2 []byte) ([]byte, error) {
	if err := Validate("apiversion/v2/forms.schema.json", v2); err != nil {
		return nil, fmt.Errorf("not an apiversion/v2 table: %w", err)
	}
	var doc map[string]any
	if err := decodeAsWritten(v2, &doc); err != nil {
		return nil, err
	}
	if doc["apiVersion"] != formsV2 {
		return nil, fmt.Errorf("not an apiversion/v2 table: apiVersion is %q", doc["apiVersion"])
	}
	doc["apiVersion"] = formsV3
	return encodeChecked(doc, "apiversion/v3/forms.schema.json")
}

// swapForms changes every apiVersion in v that names a form in next to its next version.
func swapForms(v any, next map[string]string) any {
	for from, to := range next {
		v = swapForm(v, from, to)
	}
	return v
}
