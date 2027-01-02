package reader

import (
	"bytes"
	"encoding/json"
	"net/url"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.naywee.com/contracts/v2"
)

// Rule works out a missing field's value from the rest of its thing (CT-RULE-7 x-nw-default): holder is a copy of the object the field is missing from, as written with its fixed defaults filled but no field another rule gives, and around what the product knows of the things around it. Only the holder is read as written: the objects holding it (around's up) are the thing as filled so far, so an earlier sibling or list entry may already hold rule values. ok is false when the rule gives no value, so the field stays missing.
type Rule func(holder map[string]any, around Around) (value any, ok bool)

// LinkTypeByEnds is the rule an untyped Link's type is read by in Designer's first version with markers: about when a finding is at either end, else no value.
const LinkTypeByEnds = "link-type-by-ends"

// The rules Designer's fields that its code works out are read by, each from Designer's code as e-designer d306d061b has it; the field's description names the line.
const (
	// NameFromID was a rule that gave a resource's missing name as its id; no rule of that name is read any more, as designer/v8's resourceName refuses an id-shaped name.
	//
	// Deprecated: no designer/v8 field uses it.
	NameFromID = "name-from-id"
	// NameOfEntry: a missing field is the key its thing is filed under in the object holding it, as a feature's label is its name (src/board/web/components/Inspector.tsx:271) and a property's key its name (src/cli/internal/definitions/raw.go:219-229, KeyOf).
	NameOfEntry = "name-of-entry"
	// AllWhenAbsent: a missing list means every one there is, now and later, which no list written out says, so the field stays missing (src/cli/internal/design/board.go:406-413, drawsOf: none written draws every kind).
	AllWhenAbsent = "all-when-absent"
	// EarlierRuleValue: a rule that overrides one of the same id earlier in the same rules list keeps that rule's value of a field it leaves out, the earlier entries of the id merged in order, each part it writes replacing the whole part; a new rule gives none, and Designer does not use one that leaves a part out, so a later entry of its id is a new rule again; from designer/v9 a new rule that leaves out only when is used, holding always (design 5.3), so a later entry of its id overrides it, and enabled merges like the other parts, a new rule without it being on (design 5.8) (src/cli/internal/definitions/styles.go:563-636, readRules; Designer's built-in layer holds no rule, builtin_styles.go:13, so the earlier rule is always in the same file).
	EarlierRuleValue = "earlier-rule-value"
	// SendMethodFromInitial: a Request's send with no method sends the request's initial method; with none, no value, and Designer reads the request as unsendable (src/cli/internal/taken/taken.go:288-305, bindingOf).
	SendMethodFromInitial = "send-method-from-initial"
	// ReasonFromRequires: a feature's missing reason is "needs <the kinds it requires that the design does not declare>, which this design does not declare", the built-in kinds declared too; none when it lacks nothing or shows invisible (src/cli/internal/definitions/unavailable.go:15-41).
	ReasonFromRequires = "reason-from-requires"
	// OutputFromClass: a kind's missing output is its built-in kind's when the schema is written without a class, so it amends it; else id and title, and for a finding kind (class document) id, title, status and severity (src/cli/internal/definitions/raw.go:196-217 and 249-266).
	OutputFromClass = "output-from-class"
	// AmendsBuiltinKind: a schema written without a class amends the built-in kind of its key field by field, so a field it leaves out is the built-in kind's: its label, order, namePrefix, meaning, sections or properties (src/cli/internal/definitions/raw.go:136-139 and 249-266, amendment). A schema written with a class is the whole kind, and so is one whose key is no built-in kind: its label is the kind (kindresolved.go:54-57), its order its place among the built-in kinds, none for a design's own kind, which follows them in its file's order that a decoded object does not keep (kindresolved.go:58-61), and every other field none. Whether class is written is read, never a class filled in.
	AmendsBuiltinKind = "amends-builtin-kind"
	// BuiltinOfKind: a missing field is the built-in table's value for the key its thing is filed under, a section's icon or a kind's box parts; a key the table lacks takes the design's own default entry's, else the table's default, else none (src/cli/internal/definitions/kindresolved.go:133-137, src/cli/internal/design/resolved.go:272-283).
	BuiltinOfKind = "builtin-of-kind"
	// BandsFromReadings: missing hexagon bands are the built-in bands, each standing the roles the design's readings cast in its part, arc full (src/cli/internal/design/resolved.go:285-296, bandsOf).
	BandsFromReadings = "bands-from-readings"
	// ProjectsInDataFolder: a missing projects_home is projects/ in the product's data folder on this machine (src/cli/internal/appconfig/appconfig.go:62-70, ProjectsHomeKey).
	ProjectsInDataFolder = "projects-in-data-folder"
	// ImplementationRoot: a missing implementation.root is what NW_IMPL_ROOT says, else the design's project folder (src/cli/internal/checks/conformance.go:53-66, ImplementationRoot).
	ImplementationRoot = "implementation-root"
	// BoxTextColor: a style label's missing colour inherits the text colour of whichever box wears it, which no colour written out says, so the rule fills nothing on purpose and Same and Changes read missing as inherit, never as a colour (src/cli/internal/definitions/resolve.go:230-236, drawnLabels).
	BoxTextColor = "box-text-color"
)

// The rules mankit's notify keys that its code works out are read by, each from mankit's code as its Notifications epic (ai/epic/notifications c94354b) has it; a key written empty (null) or with a word the code does not take reads as that key's default, as the code reads it (notice/shown.go:291-308, value and setting).
const (
	// NotifyUndoPlaceByKind: a missing notify.arrange.undo.place is the place of the Undo's kind, notify.<kind>.place, the kind notify.arrange.undo.kind, toast when missing, and that place its own default when missing (notice/shown.go:257-282, Undo and look). A notify.arrange.undo.place written null reads as missing, as mankit/v7 app-config says, so Fill gives it this rule's value too.
	NotifyUndoPlaceByKind = "notify-undo-place-by-kind"
	// NotifyUndoTimeFromToast: a missing notify.arrange.undo.time is notify.toast.time, 10s when missing, when the Undo's kind is toast; with question or standard no value, as the message stays until it is answered or closed (notice/shown.go:264-282, look).
	NotifyUndoTimeFromToast = "notify-undo-time-from-toast"
	// NotifyShowByFallback: a missing notify.as.<word>.show for a word mankit gives no default is the show of notify.as.fallback's word, warning when missing; when that word maps to no kind, the show of warning, standard when missing; when even that maps to none, standard. Only the kind: the Technical details and log line of a message that fell back stay with the app (notice/shown.go:231-253, display).
	NotifyShowByFallback = "notify-show-by-fallback"
	// IsDefaultFromSet: a ConfigList row's missing isDefault is the opposite of the row's own set, as a key the file does not hold is at its default (mankit/v6 and v7 config-list, owner D1113, D1135).
	IsDefaultFromSet = "is-default-from-set"
)

// ruleOf is every rule an x-nw-default may name, by its name, the one home of each.
var ruleOf = map[string]Rule{
	LinkTypeByEnds:        linkTypeByEnds,
	NameOfEntry:           nameOfEntry,
	AllWhenAbsent:         allWhenAbsent,
	EarlierRuleValue:      earlierRuleValue,
	SendMethodFromInitial: sendMethodFromInitial,
	ReasonFromRequires:    reasonFromRequires,
	OutputFromClass:       outputFromClass,
	AmendsBuiltinKind:     amendsBuiltinKind,
	BuiltinOfKind:         builtinOfKind,
	BandsFromReadings:     bandsFromReadings,
	ProjectsInDataFolder:  projectsInDataFolder,
	ImplementationRoot:    implementationRoot,
	BoxTextColor:          allWhenAbsent,

	NotifyUndoPlaceByKind:   notifyUndoPlaceByKind,
	NotifyUndoTimeFromToast: notifyUndoTimeFromToast,
	NotifyShowByFallback:    notifyShowByFallback,
	IsDefaultFromSet:        isDefaultFromSet,
}

// Rules is the name of every rule an x-nw-default may name, sorted.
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
	finding := around.Findings[from] || around.Findings[to]
	if t := LinkTypeOf("", "", finding, nil, nil); t.Type != "" {
		return t.Type, true
	}
	return nil, false
}

// nameOfEntry is the key the holder is filed under in the object holding it; none in a list or at the root.
func nameOfEntry(_ map[string]any, around Around) (any, bool) {
	return around.key, around.key != ""
}

// allWhenAbsent gives no value: a missing list is every one, which the field says by staying missing.
func allWhenAbsent(map[string]any, Around) (any, bool) {
	return nil, false
}

// ruleParts is what a new rule writes, every one, for Designer to use it.
var ruleParts = []string{"description", "given", "when", "then"}

// ruleMerged is every part the entries of an id merge in order: ruleParts, and from designer/v9 enabled, which no new rule needs to write (design 5.8).
var ruleMerged = append(slices.Clone(ruleParts), "enabled")

// versionName is a contract version's name, as contracts.VersionForm writes it, and versionNumber the number it starts with after its v, so designer/v10alpha1 is read as v10.
var (
	versionName   = regexp.MustCompile(`^` + contracts.VersionForm + `$`)
	versionNumber = regexp.MustCompile(`^[0-9]+`)
)

// ruleWritten is the parts a new rule must write for Designer to use it, by the designer/vN its schema at address is in: from designer/v9 a new rule without when holds always (design 5.3), so it is used without one; before, every part of ruleParts.
func ruleWritten(address string) []string {
	u, err := url.Parse(address)
	if err != nil {
		return ruleParts
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] != "designer" || !versionName.MatchString(parts[i+1]) {
			continue
		}
		if n, err := strconv.Atoi(versionNumber.FindString(parts[i+1][1:])); err == nil && n >= 9 {
			return []string{"description", "given", "then"}
		}
	}
	return ruleParts
}

// earlierRuleValue is the missing field's value in the rule of the holder's id as the entries before it in its rules list read, merged in order as Designer's readRules merges them. A part counts as written when its key is present; Designer also treats an empty description or a then that is no map as not written (styles.go:642-652 and 687-697), which the schema refuses (description minLength 1, then an object), so only a file the schema refuses reads differently.
func earlierRuleValue(holder map[string]any, around Around) (any, bool) {
	id, _ := holder["id"].(string)
	if id == "" || len(around.up) == 0 {
		return nil, false
	}
	rules, _ := around.up[0]["rules"].([]any)
	written := ruleWritten(around.schema)
	read := map[string]map[string]any{}
	for _, entry := range rules {
		rule, _ := entry.(map[string]any)
		if rule == nil {
			continue
		}
		if reflect.ValueOf(rule).Pointer() == reflect.ValueOf(around.self).Pointer() {
			value, ok := read[id][around.field]
			return clone(value), ok
		}
		other, _ := rule["id"].(string)
		if other == "" {
			continue
		}
		merged, known := read[other]
		if !known {
			if slices.ContainsFunc(written, func(part string) bool { _, ok := rule[part]; return !ok }) {
				continue
			}
			merged = map[string]any{}
			read[other] = merged
		}
		for _, part := range ruleMerged {
			if v, ok := rule[part]; ok {
				merged[part] = v
			}
		}
	}
	return nil, false
}

// sendMethodFromInitial is the initial method of the Request holding send: Designer sends send.method when it is not empty, else initial.method.
func sendMethodFromInitial(_ map[string]any, around Around) (any, bool) {
	if len(around.up) == 0 {
		return nil, false
	}
	initial, _ := around.up[0]["initial"].(map[string]any)
	// presence, not emptiness, as Designer reads it: an initial method written empty is the method (src/cli/internal/taken/taken.go:290-295)
	method, ok := initial["method"].(string)
	return method, ok
}

// builtinsBeside is the built-in tables (builtins.json) in the folder of the schema at address, read once a folder; nil when there are none.
func builtinsBeside(address string) map[string]any {
	u, err := url.Parse(address)
	if err != nil {
		return nil
	}
	dir := path.Dir(strings.TrimPrefix(u.Path, "/"))
	if v, ok := builtinTables.Load(dir); ok {
		return v.(map[string]any)
	}
	var tables map[string]any
	if text, err := contracts.FS.ReadFile(dir + "/builtins.json"); err == nil {
		d := json.NewDecoder(bytes.NewReader(text))
		d.UseNumber()
		if d.Decode(&tables) != nil {
			tables = nil
		}
	}
	builtinTables.Store(dir, tables)
	return tables
}

var builtinTables sync.Map

// builtin is the entry key of the built-in table name beside the rule's schema; an empty text is Designer's none (a built-in section without an icon).
func builtin(around Around, name, key string) (any, bool) {
	table, _ := builtinsBeside(around.schema)[name].(map[string]any)
	v, ok := table[key]
	if v == "" {
		return nil, false
	}
	return clone(v), ok
}

// builtinValue is the built-in table name beside the rule's schema.
func builtinValue(around Around, name string) any {
	return builtinsBeside(around.schema)[name]
}

// root is the object at the root of the thing the holder is in.
func (a Around) root(holder map[string]any) map[string]any {
	if len(a.up) == 0 {
		return holder
	}
	return a.up[len(a.up)-1]
}

// reasonFromRequires is the reason Designer gives a feature that lacks a kind it requires: a kind is declared when it is built in or the file's spec.schemas names it; every word listed is judged, an empty one too (src/cli/internal/definitions/unavailable.go:17-42).
func reasonFromRequires(holder map[string]any, around Around) (any, bool) {
	if holder["whenUndefined"] == "invisible" {
		return nil, false
	}
	spec, _ := around.root(holder)["spec"].(map[string]any)
	declared, _ := spec["schemas"].(map[string]any)
	kinds, _ := builtinValue(around, "kinds").([]any)
	requires, _ := holder["requires"].([]any)
	var lacks []string
	for _, r := range requires {
		kind, _ := r.(string)
		if _, ok := declared[kind]; ok || slices.Contains(kinds, any(kind)) {
			continue
		}
		lacks = append(lacks, kind)
	}
	if len(lacks) == 0 {
		return nil, false
	}
	return "needs " + strings.Join(lacks, ", ") + ", which this design does not declare", true
}

// outputFromClass is the built-in kind's output for a schema written without a class, else the columns its class gives.
func outputFromClass(holder map[string]any, around Around) (any, bool) {
	if _, whole := holder["class"]; !whole {
		if v, ok := builtin(around, "output", around.key); ok {
			return v, true
		}
	}
	columns := []any{"id", "title"}
	if holder["class"] == "document" {
		columns = append(columns, "status", "severity")
	}
	return map[string]any{"columns": columns}, true
}

// amendsBuiltinKind is the built-in kind's value of the missing field for a schema written without a class, from the table of the field's name; else, for a whole kind, the kind as its label and its place among the built-in kinds as its order, and none of any other field.
func amendsBuiltinKind(holder map[string]any, around Around) (any, bool) {
	if _, whole := holder["class"]; !whole {
		if v, ok := builtin(around, around.field, around.key); ok {
			return v, true
		}
	}
	switch around.field {
	case "label":
		return nameOfEntry(holder, around)
	case "order":
		kinds, _ := builtinValue(around, "kinds").([]any)
		if i := slices.Index(kinds, any(around.key)); i >= 0 {
			return json.Number(strconv.Itoa(i)), true
		}
	}
	return nil, false
}

// builtinOfKind is the built-in table's value of the missing field for the holder's key; a key it lacks takes the design's own default entry's value, then the table's default. A kind's box parts are keyed by the kind lowercased, the design's own entries too, as Designer folds ui.node keys (src/cli/internal/design/board.go:464-465, uiKind), and taken as written (resolved.go:194-199); a section's id is taken as written (definitions/kindresolved.go:133-137).
func builtinOfKind(_ map[string]any, around Around) (any, bool) {
	key, fold := around.key, around.field == "parts"
	if fold {
		key = strings.ToLower(key)
	}
	if v, ok := builtin(around, around.field, key); ok {
		return v, true
	}
	if key == "" {
		return nil, false
	}
	if _, ok := builtin(around, around.field, "default"); !ok {
		return nil, false
	}
	if len(around.up) > 0 {
		for _, name := range sortedNames(around.up[0]) {
			if name != "default" && !(fold && strings.ToLower(name) == "default") {
				continue
			}
			own, _ := around.up[0][name].(map[string]any)
			if v, ok := own[around.field]; ok {
				return clone(v), true
			}
		}
	}
	return builtin(around, around.field, "default")
}

// bandsFromReadings is the built-in bands, each with the roles the readings cast in its part; with no readings the roles are not known, so it fills nothing.
func bandsFromReadings(_ map[string]any, around Around) (any, bool) {
	cast, ok := around.Readings["hexagon"].(map[string]any)
	if !ok {
		return nil, false
	}
	bands, _ := builtinValue(around, "hexagon").([]any)
	out := []any{}
	for _, b := range bands {
		band, _ := b.(map[string]any)
		roles, _ := cast[partOf(band)].([]any)
		out = append(out, map[string]any{"label": band["label"], "roles": append([]any{}, roles...), "arc": "full"})
	}
	return out, len(out) > 0
}

// partOf is a built-in band's hexagon part.
func partOf(band map[string]any) string {
	part, _ := band["part"].(string)
	return part
}

// projectsInDataFolder is projects/ in the data folder around gives.
func projectsInDataFolder(_ map[string]any, around Around) (any, bool) {
	if around.DataFolder == "" {
		return nil, false
	}
	return filepath.Join(around.DataFolder, "projects"), true
}

// implementationRoot is NW_IMPL_ROOT, trimmed, else the design's project folder.
func implementationRoot(_ map[string]any, around Around) (any, bool) {
	if v := strings.TrimSpace(around.ImplRoot); v != "" {
		return v, true
	}
	return around.ProjectFolder, around.ProjectFolder != ""
}

// mankit's notify words and the defaults of its keys, as its code has them (notice/shown.go:29-59, Keys), the same as mankit/v7 app-config's defaults.
var (
	notifyKinds    = []string{"question", "toast", "standard"}
	notifyPlaces   = []string{"center", "top-center", "top-right", "bottom-right", "bottom-left"}
	notifyDefaults = map[string]string{
		"notify.as.question.show":  "question",
		"notify.as.success.show":   "toast",
		"notify.as.info.show":      "toast",
		"notify.as.warning.show":   "standard",
		"notify.as.error.show":     "standard",
		"notify.as.fallback":       "warning",
		"notify.question.place":    "center",
		"notify.toast.place":       "bottom-right",
		"notify.standard.place":    "bottom-right",
		"notify.toast.time":        "10s",
		"notify.arrange.undo.kind": "toast",
	}
)

// notifySetting is key's value in holder, its default when missing or empty (notice/shown.go:300-308, setting).
func notifySetting(holder map[string]any, key string) string {
	if v, _ := holder[key].(string); v != "" {
		return v
	}
	return notifyDefaults[key]
}

// notifyValue is key's value in holder when it is one of allowed, else its default (notice/shown.go:291-297, value).
func notifyValue(holder map[string]any, key string, allowed []string) string {
	if v := notifySetting(holder, key); slices.Contains(allowed, v) {
		return v
	}
	return notifyDefaults[key]
}

// notifyUndoKind is the Undo after Arrange's kind (notice/shown.go:259, Undo).
func notifyUndoKind(holder map[string]any) string {
	return notifyValue(holder, "notify.arrange.undo.kind", notifyKinds)
}

// notifyUndoPlaceByKind is the place of the Undo's kind, as look reads it with no undo place set.
func notifyUndoPlaceByKind(holder map[string]any, _ Around) (any, bool) {
	return notifyValue(holder, "notify."+notifyUndoKind(holder)+".place", notifyPlaces), true
}

// notifyUndoTimeFromToast is notify.toast.time when the Undo is a toast, as look reads it with no undo time set; the schema refuses a time the code would not take.
func notifyUndoTimeFromToast(holder map[string]any, _ Around) (any, bool) {
	if notifyUndoKind(holder) != "toast" {
		return nil, false
	}
	return notifySetting(holder, "notify.toast.time"), true
}

// notifyShowByFallback is the kind a message of the missing field's word is shown as, its word mapping to none.
func notifyShowByFallback(holder map[string]any, _ Around) (any, bool) {
	for _, word := range []string{notifySetting(holder, "notify.as.fallback"), notifyDefaults["notify.as.fallback"]} {
		if kind := notifySetting(holder, "notify.as."+word+".show"); slices.Contains(notifyKinds, kind) {
			return kind, true
		}
	}
	return "standard", true
}

// isDefaultFromSet is the opposite of the row's set; no value when the row gives none, which the schema refuses, as set is required.
func isDefaultFromSet(holder map[string]any, _ Around) (any, bool) {
	set, ok := holder["set"].(bool)
	return !set, ok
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

// LinkTypeOf is the one reading of a Link's type, moved from designer#762. written is its spec.type, "" for none, read first: about or flow decides alone. With none, or a bad one, a link with a finding at an end is about by default, written nowhere (D480); else it means what its label meant before types (designer/v7), each list asked on its own: about when annotates names the label, flow when traverses does. labelKey is the label already folded with LabelKey (designer/v7 compares labels that way), and annotates and traverses are keyed the same way; the default never makes a link flow nor takes flow from it.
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
