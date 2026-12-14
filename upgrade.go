package contracts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"sort"
	"strings"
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
	if err := json.Unmarshal(enveloped, &doc); err != nil {
		return nil, err
	}
	return encodeChecked(doc, MankitSchema("v2", head.Kind))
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
	if err := json.Unmarshal(v2, &doc); err != nil {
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
	if err := json.Unmarshal(enveloped, &doc); err != nil {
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
	if err := json.Unmarshal(up, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = licenserV3
	doc["source"].(map[string]any)["contract"] = "v3"
	return encodeChecked(doc, LicenserSchema("v3", head.Kind))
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
	if err := json.Unmarshal(enveloped, &doc); err != nil {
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
	if err := json.Unmarshal(v1, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = "naywee/hubman/catalog/v2"
	return encodeChecked(doc, "hubman/v2/catalog.schema.json")
}

const (
	controlRoomV1 = "elderlygate/control-room/app/v1"
	controlRoomV2 = "naywee/control-room/app/v2"
)

// UpgradeControlRoom is the step from control-room/app/v1 to v2: the envelope step to envelope/v3, then the app's own form and contract.
// Only the four kinds control-room/v1 has a schema for move; no build gave its other kinds in an envelope, so they are refused, as is anything that is not a v1 answer.
// The data means the same in both but for three things: a WorkList's mvps, which v1 never read, is null, v2's word for not read; an OutlawList's err, prs_gap and tags_cut become gaps in words, and its cards and branches lose the fields v2 no longer gives (who made a card and when, its tags, a branch's last commit).
// A v1 outlaw branch GitHub could not compare (err, unrelated) is refused rather than given ahead and behind it does not know.
func UpgradeControlRoom(v1 []byte) ([]byte, error) {
	var head struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
	}
	if err := json.Unmarshal(v1, &head); err != nil {
		return nil, err
	}
	if head.APIVersion != controlRoomV1 {
		return nil, fmt.Errorf("not a control-room/app/v1 answer: apiVersion is %q", head.APIVersion)
	}
	if err := Validate(ControlRoomSchema("v1", head.Kind), v1); err != nil {
		return nil, fmt.Errorf("not a control-room/app/v1 %s: %w", head.Kind, err)
	}
	enveloped, err := UpgradeEnvelopeV3(v1)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(enveloped, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = controlRoomV2
	doc["source"].(map[string]any)["contract"] = "v2"
	switch data, _ := doc["data"].(map[string]any); head.Kind {
	case "WorkList":
		data["mvps"] = nil
	case "OutlawList":
		if err := upOutlaws(data); err != nil {
			return nil, err
		}
	}
	return encodeChecked(doc, ControlRoomSchema("v2", head.Kind))
}

// upOutlaws gives a v1 outlaw report's data v2's shape: what could not be read moves into gaps, and the fields v2 no longer gives go.
func upOutlaws(data map[string]any) error {
	gaps, _ := data["gaps"].([]any)
	if s, _ := data["err"].(string); s != "" {
		gaps = append(gaps, "no repository's labels could be read: "+s)
	}
	if s, _ := data["prs_gap"].(string); s != "" {
		gaps = append(gaps, "no open pull request could be read: "+s)
	}
	for _, p := range asList(data["tags_cut"]) {
		gaps = append(gaps, fmt.Sprintf("%s's board: kanban cut its cards' tags, so every card there counts as having no epic and no feature", p))
	}
	if len(gaps) > 0 {
		data["gaps"] = gaps
	}
	delete(data, "err")
	delete(data, "prs_gap")
	delete(data, "tags_cut")
	for _, c := range asList(data["cards"]) {
		card := c.(map[string]any)
		for _, f := range []string{"tags", "in_progress", "created", "created_by", "agent"} {
			delete(card, f)
		}
	}
	for _, b := range asList(data["branches"]) {
		branch := b.(map[string]any)
		if s, _ := branch["err"].(string); s != "" || branch["unrelated"] == true {
			return fmt.Errorf("control-room/app/v2 has no outlaw branch GitHub could not compare: %v", branch["name"])
		}
		delete(branch, "err")
		delete(branch, "unrelated")
		delete(branch, "last_commit")
	}
	return nil
}

// asList is v as a JSON list, none when it is null or absent.
func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// ControlRoomSchema is the schema of a control-room answer kind.
func ControlRoomSchema(version, kind string) string {
	return "control-room/" + version + "/" + schemaFile(kind)
}

const (
	designerV1   = "elderlygate/designer/app/v1"
	designerV2   = "naywee/designer/app/v2"
	designFormV2 = "elderlygate/designer/design/v2"
	designFormV3 = "naywee/designer/design/v3"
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
	if err := json.Unmarshal(enveloped, &doc); err != nil {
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

// mankitOf is the mankit versions whose answers each designer version gives, newest first: designer/app/v1 is on mankit/v1's envelope, designer/app/v2 on envelope/v3 with mankit/v4's answers.
var mankitOf = map[string][]string{"v1": {"v1"}, "v2": {"v4"}}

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
	rs := []rune(kind)
	for i, r := range rs {
		// A run of capitals is one word, as MVP in MVPList: a new word starts at a capital after a small letter, or at the last capital of a run before a small one.
		if i > 0 && unicode.IsUpper(r) && (unicode.IsLower(rs[i-1]) || i+1 < len(rs) && unicode.IsLower(rs[i+1]) && unicode.IsUpper(rs[i-1])) {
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
	questionV1 = "elderlygate/contracts/question/v1"
	questionV2 = "naywee/contracts/question/v2"
	versionV1  = "elderlygate/contracts/version/v1"
	versionV2  = "naywee/contracts/version/v2"
	formsV1    = "elderlygate/contracts/app/v1"
	formsV2    = "naywee/contracts/forms/v2"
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
	if err := json.Unmarshal(v2, &doc); err != nil {
		return nil, err
	}
	for _, p := range doc["errors"].([]any) {
		p.(map[string]any)["apiVersion"] = problemV2
	}
	return encodeChecked(doc, "envelope/v3/envelope.schema.json")
}

// UpgradeProblem is the step from problem/v1 to problem/v2 for a Problem on its own: only its apiVersion changes.
func UpgradeProblem(v1 []byte) ([]byte, error) {
	if err := Validate("problem/v1/problem.schema.json", v1); err != nil {
		return nil, fmt.Errorf("not a problem/v1 Problem: %w", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(v1, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = problemV2
	return encodeChecked(doc, "problem/v2/problem.schema.json")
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
	if err := json.Unmarshal(up, &doc); err != nil {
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
	if err := json.Unmarshal(up, &doc); err != nil {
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
	if err := json.Unmarshal(v1, &doc); err != nil {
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
	if err := json.Unmarshal(v2, &doc); err != nil {
		return nil, err
	}
	doc["apiVersion"] = licenseFileV3
	return encodeChecked(doc, "mankit/v4/license-file.schema.json")
}

// licenseFileV3 is the license file's naywee form (mankit/v4 license-file).
const licenseFileV3 = "naywee/mankit/license/v3"

// UpgradeForms is the step from the apiVersion forms table apiversion/v1 to v2: its own apiVersion takes naywee; every row is the same but for hubman's upgrade command, left out.
func UpgradeForms(v1 []byte) ([]byte, error) {
	if err := Validate("apiversion/v1/forms.schema.json", v1); err != nil {
		return nil, fmt.Errorf("not an apiversion/v1 table: %w", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(v1, &doc); err != nil {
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

// swapForms changes every apiVersion in v that names a form in next to its next version.
func swapForms(v any, next map[string]string) any {
	for from, to := range next {
		v = swapForm(v, from, to)
	}
	return v
}
