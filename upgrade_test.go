package contracts_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"go.naywee.com/contracts/v2"
	"go.naywee.com/contracts/v2/reader"
)

// steps is every upgrade step by its folder in testdata/upgrade, with the schema of the version it reads and the version it makes, each by the answer's kind.
var steps = map[string]struct {
	step     func([]byte) ([]byte, error)
	from, to func(kind string) string
}{
	"envelope/v1-v2": {contracts.UpgradeEnvelope, fixed("envelope/v1/envelope.schema.json"), fixed("envelope/v2/envelope.schema.json")},
	"designer/v1-v2": {contracts.UpgradeDesigner, designerSchema("v1"), designerSchema("v2")},
	"designer/v2-v3": {contracts.UpgradeDesignerV3, designerSchema("v2"), designerSchema("v3")},
	"designer/v3-v4": {contracts.UpgradeDesignerV4, designerSchema("v3"), designerSchema("v4")},
	"designer/v4-v5": {contracts.UpgradeDesignerV5, designerSchema("v4"), designerSchema("v5")},
	"designer/v5-v6": {contracts.UpgradeDesignerV6, designerSchema("v5"), designerSchema("v6")},
	"designer/v6-v7": {contracts.UpgradeDesignerV7, designerSchema("v6"), designerSchema("v7")},
	"designer/v7-v8": {contracts.UpgradeDesignerV8, designerSchema("v7"), designerSchema("v8")},
	"designer/v8-v9": {contracts.UpgradeDesignerV9, designerSchema("v8"), designerSchema("v9")},
	// One file of a design, read with Designer's built-in features.edges: calls traverses, related annotates.
	"design-file/v5-v6": {reader.UpgradeDesignFileV6(strings.ToLower, map[string]bool{"related": true}, map[string]bool{"calls": true}), designFile(0), designFile(1)},
	// One file of a design, read with Blocker and Risk as finding kinds and Book, Block and Group as plain ones.
	"design-file/v6-v7":    {reader.UpgradeDesignFileV7(reader.Findings{"Blocker": true, "Risk": true}, map[string]bool{"Book": true, "Block": true, "Group": true}), designFileV7(0), designFileV7(1)},
	"mankit/v1-v2":         {contracts.UpgradeMankit, mankitSchema("v1"), mankitSchema("v2")},
	"mankit/v2-v3":         {contracts.UpgradeLicenseShow, mankitSchema("v2"), mankitSchema("v3")},
	"rule-kit/v1-v2":       {contracts.UpgradeRuleKitRule, fixed("rule-kit/v1/rule.schema.json"), fixed("rule-kit/v2/rule.schema.json")},
	"rule-kit/v2-v3":       {contracts.UpgradeRuleKitRuleV3, fixed("rule-kit/v2/rule.schema.json"), fixed("rule-kit/v3/rule.schema.json")},
	"rule-kit/v1-v3":       {contracts.UpgradeRuleKitRuleV3, fixed("rule-kit/v1/rule.schema.json"), fixed("rule-kit/v3/rule.schema.json")}, // a v1 rule goes v1 to v2 to v3 in the same step
	"licenser/v1-v2":       {contracts.UpgradeLicenser, licenserSchema("v1"), licenserSchema("v2")},
	"licenser/v2-v3":       {contracts.UpgradeLicenserV3, licenserSchema("v2"), licenserSchema("v3")},
	"licenser/v3-v4":       {contracts.UpgradeLicenserV4, licenserSchema("v3"), licenserSchema("v4")},
	"hubman/v1-v2":         {contracts.UpgradeHubman, hubmanSchema("v1"), hubmanSchema("v2")},
	"hubman-catalog/v1-v2": {contracts.UpgradeHubmanCatalog, fixed("hubman/v1/catalog.schema.json"), fixed("hubman/v2/catalog.schema.json")},
	"license-file/v2-v3":   {contracts.UpgradeLicenseFile, fixed("mankit/v3/license-file.schema.json"), fixed("mankit/v4/license-file.schema.json")},
	"envelope/v2-v3":       {contracts.UpgradeEnvelopeV3, fixed("envelope/v2/envelope.schema.json"), fixed("envelope/v3/envelope.schema.json")},
	"envelope/v3-v4":       {contracts.UpgradeEnvelopeV4, fixed("envelope/v3/envelope.schema.json"), fixed("envelope/v4/envelope.schema.json")},
	"problem/v1-v2":        {contracts.UpgradeProblem, fixed("problem/v1/problem.schema.json"), fixed("problem/v2/problem.schema.json")},
	"problem/v2-v3":        {contracts.UpgradeProblemV3, fixed("problem/v2/problem.schema.json"), fixed("problem/v3/problem.schema.json")},
	"event/v1-v2":          {contracts.UpgradeEvent, fixed("event/v1/event.schema.json"), fixed("event/v2/event.schema.json")},
	"event/v2-v3":          {contracts.UpgradeEventV3, fixed("event/v2/event.schema.json"), fixed("event/v3/event.schema.json")},
	"question/v1-v2":       {contracts.UpgradeQuestion, fixed("question/v1/question.schema.json"), fixed("question/v2/question.schema.json")},
	"version/v1-v2":        {contracts.UpgradeVersion, fixed("version/v1/version.schema.json"), fixed("version/v2/version.schema.json")},
	"mankit/v3-v4":         {contracts.UpgradeMankitV4, contracts.MankitV3Schema, mankitSchema("v4")},
	"mankit/v4-v5":         {contracts.UpgradeMankitV5, mankitSchema("v4"), mankitSchema("v5")},
	"mankit/v5-v6":         {contracts.UpgradeMankitV6, mankitSchema("v5"), mankitSchema("v6")},
	"mankit/v4-v7":         {contracts.UpgradeMankitV7, mankitV4Answer, mankitSchema("v7")},
	"mankit/v5-v7":         {contracts.UpgradeMankitV7, mankitSchema("v5"), mankitSchema("v7")},
	"mankit/v6-v7":         {contracts.UpgradeMankitV7, mankitSchema("v6"), mankitSchema("v7")},
	// A released mankit file form and its naywee next version, each kind in the set it was released in.
	"mankit-file/v1-v2": {contracts.UpgradeMankitFile, contracts.MankitFileSchema, mankitSchema("v4")},
	"apiversion/v1-v2":  {contracts.UpgradeForms, fixed("apiversion/v1/forms.schema.json"), fixed("apiversion/v2/forms.schema.json")},
	"apiversion/v2-v3":  {contracts.UpgradeFormsV3, fixed("apiversion/v2/forms.schema.json"), fixed("apiversion/v3/forms.schema.json")},
	// A mankit file kept on disk, config.yaml or a diagnostics report, read at mankit/v7: its form stays, as v7 only says what a reader uses for each missing field, so the step takes the file as it is.
	"mankit-file/v5-v7": {func(b []byte) ([]byte, error) { return b, nil }, mankitFile("v5"), mankitFile("v7")},
	// The server record a detached serve writes, read at mankit/v7: its form naywee/mankit/server/v2 stays, as with config.yaml, so the step takes the record as it is.
	"mankit-file/v4-v7": {func(b []byte) ([]byte, error) { return b, nil }, mankitFile("v4"), mankitFile("v7")},
	// A license payload, moved for nw-licenser to sign again, as a signed file cannot be.
	"license-payload/v3-v4": {contracts.UpgradeLicensePayload, fixed("mankit/v3/license-payload.schema.json"), fixed("mankit/v5/license-payload.schema.json")},
}

// designFile is the schema of a design file kind at design/v5 (0) or design/v6 (1).
func designFile(form int) func(string) string {
	return func(kind string) string {
		from, to := reader.DesignFileSchemas(kind)
		return []string{from, to}[form]
	}
}

// designFileV7 is the schema of a design file kind at design/v6 (0) or design/v7 (1).
func designFileV7(form int) func(string) string {
	return func(kind string) string {
		from, to := reader.DesignFileSchemasV7(kind)
		return []string{from, to}[form]
	}
}

func fixed(schema string) func(string) string { return func(string) string { return schema } }

func designerSchema(version string) func(string) string {
	return func(kind string) string { return contracts.DesignerSchema(version, kind) }
}

func mankitSchema(version string) func(string) string {
	return func(kind string) string { return contracts.MankitSchema(version, kind) }
}

// mankitV4Answer is the schema of a mankit/v4 answer kind; mankit/v4 names its CommandList's after the route, commands.schema.json.
func mankitV4Answer(kind string) string {
	if kind == "CommandList" {
		return "mankit/v4/commands.schema.json"
	}
	return contracts.MankitSchema("v4", kind)
}

// mankitFile is the schema of a mankit file kept on disk at a mankit version: an app's config.yaml (Config) or a diagnostics report.
func mankitFile(version string) func(string) string {
	return func(kind string) string {
		if kind == "Config" {
			return "mankit/" + version + "/app-config.schema.json"
		}
		return contracts.MankitSchema(version, kind)
	}
}

func licenserSchema(version string) func(string) string {
	return func(kind string) string { return contracts.LicenserSchema(version, kind) }
}

// hubmanSchema is the schema of a hubman answer kind; hubman/v1 has no Error schema, so a v1 Error meets the envelope.
func hubmanSchema(version string) func(string) string {
	return func(kind string) string {
		if version == "v1" && kind == "Error" {
			return "envelope/v2/envelope.schema.json"
		}
		return contracts.HubmanSchema(version, kind)
	}
}

// stepOf is the step of a file in testdata/upgrade/<dir>/<from>-<to>/, or a failure naming the folder with no step.
func stepOf(t *testing.T, path string) (func([]byte) ([]byte, error), func(string) string, func(string) string) {
	t.Helper()
	folder := filepath.ToSlash(strings.TrimPrefix(filepath.Dir(path), filepath.Join("testdata", "upgrade")+string(filepath.Separator)))
	s, ok := steps[folder]
	if !ok {
		t.Fatalf("no upgrade step for %s", folder)
	}
	return s.step, s.from, s.to
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func decode(t *testing.T, b []byte) any {
	t.Helper()
	// Numbers are compared as written, so a step that turns 7.0 into 7 fails.
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, b)
	}
	return v
}

// versionsOf is the two versions of a file in testdata/upgrade/<dir>/<from>-<to>/, by its folder's name.
func versionsOf(path string) (from, to string) {
	from, to, _ = strings.Cut(filepath.Base(filepath.Dir(path)), "-")
	return from, to
}

// Each pair in testdata/upgrade/<dir>/<from>-<to>/ is an answer of the older version, <case>.<from>.json, and the answer its step makes of it, <case>.<to>.json, each meeting its own version (CT-RULE-3).
func TestUpgradeStepsMatchTheirSamples(t *testing.T) {
	files, _ := filepath.Glob("testdata/upgrade/*/*/*.json")
	var pairs []string
	for _, path := range files {
		if from, _ := versionsOf(path); strings.HasSuffix(path, "."+from+".json") {
			pairs = append(pairs, path)
		}
	}
	if len(pairs) == 0 {
		t.Fatal("no upgrade pairs found")
	}
	for _, path := range pairs {
		t.Run(path, func(t *testing.T) {
			step, fromSchema, toSchema := stepOf(t, path)
			from, to := versionsOf(path)
			older, want := readFile(t, path), readFile(t, strings.TrimSuffix(path, "."+from+".json")+"."+to+".json")
			kind := kindOf(t, older)
			if err := contracts.Validate(fromSchema(kind), older); err != nil {
				t.Fatalf("the sample read does not meet %s: %v", fromSchema(kind), err)
			}
			if err := contracts.Validate(toSchema(kind), want); err != nil {
				t.Fatalf("the sample made does not meet %s: %v", toSchema(kind), err)
			}
			got, err := step(older)
			if err != nil {
				t.Fatal(err)
			}
			// A detail is read by people, so <, > and & stay as they are.
			if strings.Contains(string(got), `\u003c`) || strings.Contains(string(got), `\u0026`) {
				t.Fatalf("the step escaped text meant for people:\n%s", got)
			}
			if !reflect.DeepEqual(decode(t, got), decode(t, want)) {
				t.Fatalf("the step gave\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func kindOf(t *testing.T, b []byte) string {
	t.Helper()
	var head struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		t.Fatal(err)
	}
	return head.Kind
}

// Every file in testdata/upgrade is part of one pair, or refused: a sample with no partner is a pair cut in half.
func TestEveryUpgradeSampleHasItsPartner(t *testing.T) {
	files, err := filepath.Glob("testdata/upgrade/*/*/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		from, to := versionsOf(path)
		var partner string
		switch {
		case strings.HasSuffix(path, ".refused.json"):
			continue
		case strings.HasSuffix(path, "."+from+".json"):
			partner = strings.TrimSuffix(path, "."+from+".json") + "." + to + ".json"
		case strings.HasSuffix(path, "."+to+".json"):
			partner = strings.TrimSuffix(path, "."+to+".json") + "." + from + ".json"
		default:
			t.Errorf("%s is neither a .%s.json, a .%s.json nor a .refused.json", path, from, to)
			continue
		}
		if _, err := os.Stat(partner); err != nil {
			t.Errorf("%s has no partner %s", path, partner)
		}
	}
}

// What a step must refuse, and why: each <case>.refused.json beside <case>.refused.txt, the words its error must hold, so a sample refused for another reason fails.
func TestUpgradeStepsRefuseWhatIsNotTheirs(t *testing.T) {
	refused, err := filepath.Glob("testdata/upgrade/*/*/*.refused.json")
	if err != nil || len(refused) == 0 {
		t.Fatalf("no refused upgrade samples found: %v", err)
	}
	for _, path := range refused {
		t.Run(path, func(t *testing.T) {
			step, _, _ := stepOf(t, path)
			want := strings.TrimSpace(string(readFile(t, strings.TrimSuffix(path, ".json")+".txt")))
			out, err := step(readFile(t, path))
			if err == nil {
				t.Fatalf("the step took it and gave\n%s", out)
			}
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("refused for another reason: %v\nwant it to say %q", err, want)
			}
		})
	}
}

// Every code of UpgradeRuleKitRuleV3's list has a refused sample, refused with a RuleRefused that carries that code, so a reader can log it.
func TestEveryRuleV3CodeHasARefusedSample(t *testing.T) {
	seen := map[string]bool{}
	refused, _ := filepath.Glob("testdata/upgrade/rule-kit/v2-v3/*.refused.json")
	for _, path := range refused {
		code := strings.TrimSpace(string(readFile(t, strings.TrimSuffix(path, ".json")+".txt")))
		if _, ok := contracts.RuleV3Codes[code]; !ok {
			continue
		}
		_, err := contracts.UpgradeRuleKitRuleV3(readFile(t, path))
		var refusal *contracts.RuleRefused
		if !errors.As(err, &refusal) || refusal.Code != code {
			t.Errorf("%s: refused with %v, want a RuleRefused with code %s", path, err, code)
		}
		seen[code] = true
	}
	for code := range contracts.RuleV3Codes {
		if !seen[code] {
			t.Errorf("code %s has no refused sample in testdata/upgrade/rule-kit/v2-v3", code)
		}
	}
}

// Each code DesignerRulesV9 refuses a designer/v8 rule with has a refused sample, a design file or an answer whose step refuses it with that code (CT-RULE-3).
func TestEveryDesignerRuleV9CodeHasARefusedSample(t *testing.T) {
	seen := map[string]bool{}
	for _, folder := range []string{"design-file/v6-v7", "designer/v8-v9"} {
		refused, _ := filepath.Glob(filepath.Join("testdata", "upgrade", folder, "*.refused.json"))
		for _, path := range refused {
			code := strings.TrimSpace(string(readFile(t, strings.TrimSuffix(path, ".json")+".txt")))
			if _, ok := contracts.DesignerRuleV9Codes[code]; !ok {
				continue
			}
			_, err := steps[folder].step(readFile(t, path))
			var refusal *contracts.RuleRefused
			if !errors.As(err, &refusal) || refusal.Code != code {
				t.Errorf("%s: refused with %v, want a RuleRefused with code %s", path, err, code)
			}
			seen[code] = true
		}
	}
	for code := range contracts.DesignerRuleV9Codes {
		if !seen[code] {
			t.Errorf("code %s has no refused sample in testdata/upgrade/design-file/v6-v7 or designer/v8-v9", code)
		}
	}
}

// A designer/v8 rule's then.animation, beside a when, a look, looks for Designer or a for, stays then.animation as written through both steps (D763), where design/v7 once refused it as an additional property; the answer made meets designer/v9, and each rule it makes with none of Designer's own actions (then.product, which only designer/v9's schema knows) is a rule-kit/v3 rule alone.
func TestThenAnimationIsCarried(t *testing.T) {
	for path, rulesOf := range map[string]func(map[string]any) []any{
		"testdata/upgrade/design-file/v6-v7/a-rule-animation.v6.json":   func(d map[string]any) []any { return d["spec"].(map[string]any)["rules"].([]any) },
		"testdata/upgrade/designer/v8-v9/config-then-animation.v8.json": func(d map[string]any) []any { return d["data"].(map[string]any)["rules"].([]any) },
	} {
		t.Run(path, func(t *testing.T) {
			step, _, toSchema := stepOf(t, path)
			got, err := step(readFile(t, path))
			if err != nil {
				t.Fatalf("the step refused a then.animation: %v", err)
			}
			if err := contracts.Validate(toSchema(kindOf(t, got)), got); err != nil {
				t.Fatalf("the answer made does not meet %s: %v", toSchema(kindOf(t, got)), err)
			}
			var doc map[string]any
			if err := json.Unmarshal(got, &doc); err != nil {
				t.Fatal(err)
			}
			animated := 0
			for _, r := range rulesOf(doc) {
				rule := r.(map[string]any)
				then, _ := rule["then"].(map[string]any)
				if then["animation"] == "pulse" {
					animated++
				}
				if _, own := then["product"]; own {
					continue
				}
				spec := map[string]any{"description": rule["description"], "given": rule["given"], "when": rule["when"], "then": rule["then"]}
				one, _ := json.Marshal(map[string]any{"apiVersion": "naywee/rule-kit/rule/v3", "kind": "Rule", "metadata": map[string]any{"id": rule["id"]}, "spec": spec})
				if err := contracts.Validate("rule-kit/v3/rule.schema.json", one); err != nil {
					t.Errorf("rule %v is no rule-kit/v3 rule: %v\n%s", rule["id"], err, one)
				}
			}
			if animated != 3 {
				t.Errorf("%d rules keep then.animation: pulse, want 3:\n%s", animated, got)
			}
		})
	}
}

// designer/app/v2 gives mankit's answers rather than copies, on envelope/v3 as mankit/v4's; its own kinds stay its own, and a mankit file that is no answer, such as the license file or a server record, is never one of its answers.
func TestDesignerV2TakesMankitsAnswers(t *testing.T) {
	for kind, want := range map[string]string{
		"FeatureList": "mankit/v4/feature-list.schema.json",
		"Help":        "mankit/v4/help.schema.json",
		"Server":      "designer/v2/server.schema.json",
		"Board":       "designer/v2/board.schema.json",
		"LicenseFile": "designer/v2/license-file.schema.json",
	} {
		if got := contracts.DesignerSchema("v2", kind); got != want {
			t.Errorf("%s: %s, want %s", kind, got, want)
		}
	}
}

// designer/app/v10alpha1 takes mankit's answers as v9 does: its ConfigCheck is mankit/v5's and its ConfigList mankit/v6's, so DesignerSchema names a file that is in FS for each (Leonardo's review of contracts#427).
func TestDesignerV10alpha1TakesMankitsAnswersAsV9(t *testing.T) {
	for kind, want := range map[string]string{
		"ConfigCheck": "mankit/v5/config-check.schema.json",
		"ConfigList":  "mankit/v6/config-list.schema.json",
	} {
		got := contracts.DesignerSchema("v10alpha1", kind)
		if got != want {
			t.Errorf("%s: %s, want %s", kind, got, want)
			continue
		}
		if _, err := fs.Stat(contracts.FS, got); err != nil {
			t.Errorf("%s: %s is not in contracts: %v", kind, got, err)
		}
	}
}

// designer/app/v8 holds mankit/v7's migrate answers in files of its own (D1081, D1084), as mankit/v7 is no version v8 takes mankit's answers from; mankit's ConfigCheck stays mankit/v5's and its ConfigList mankit/v6's. DesignerSchema names designer/v8's path even for a file that is not there, so each file named must be in FS, and each migrate kind's designer/v8 sample must meet it.
func TestDesignerV8HoldsTheMigrateAnswers(t *testing.T) {
	for kind, c := range map[string]struct{ schema, sample string }{
		"MigrateReport":     {"designer/v8/migrate-report.schema.json", "designer/v8/samples/migrate-report.json"},
		"MigrateReportList": {"designer/v8/migrate-report-list.schema.json", "designer/v8/samples/migrate-report-list.json"},
		"ConfigCheck":       {"mankit/v5/config-check.schema.json", ""},
		"ConfigList":        {"mankit/v6/config-list.schema.json", ""},
	} {
		got := contracts.DesignerSchema("v8", kind)
		if got != c.schema {
			t.Errorf("%s: %s, want %s", kind, got, c.schema)
			continue
		}
		if _, err := fs.Stat(contracts.FS, got); err != nil {
			t.Errorf("%s: %s is not in contracts: %v", kind, got, err)
			continue
		}
		if c.sample == "" {
			continue
		}
		sample, err := fs.ReadFile(contracts.FS, c.sample)
		if err != nil {
			t.Errorf("%s: no sample %s: %v", kind, c.sample, err)
			continue
		}
		if err := contracts.Validate(got, sample); err != nil {
			t.Errorf("%s: %s does not meet %s: %v", kind, c.sample, got, err)
		}
	}
}

// A released mankit file kind private to one app is read by the set it was released in: the trial note by mankit/v3, the server record and store journal by mankit/v1; the shared queue files and the license are none.
func TestMankitFileKindsAreReadInTheirReleasedSet(t *testing.T) {
	for kind, want := range map[string]string{
		"TrialStarted": "mankit/v3/trial-started.schema.json",
		"Server":       "mankit/v1/server.schema.json",
		"QueueBackend": "",
		"StoreJournal": "mankit/v1/store-journal.schema.json",
		"License":      "",
	} {
		if got := contracts.MankitFileSchema(kind); got != want {
			t.Errorf("%s: %q, want %q", kind, got, want)
		}
	}
}

// ReasonOf gives each word its type and reason by the one mapping, a word it does not list as the type, and TakenFile refuses a machine path, as problem/v2 refuses one.
func TestReasonOfAndTakenFileAreTheOneMapping(t *testing.T) {
	for code, want := range map[string][2]string{
		"unconfirmed":      {"refused", "unconfirmed"},
		"design_gone":      {"not_found", "design_gone"},
		"unsupported_form": {"refused", "unsupported_form"},
		"old_form":         {"old", ""},
		"conflict":         {"conflict", ""},
	} {
		if typ, reason := contracts.ReasonOf(code); typ != want[0] || reason != want[1] {
			t.Errorf("%s: %s/%s, want %s/%s", code, typ, reason, want[0], want[1])
		}
	}
	for file, taken := range map[string]bool{"block/a.yml": true, "/home/me/a.yml": false, "C:/a.yml": false, "../a.yml": false, "~/a.yml": false} {
		if contracts.TakenFile(file) != taken {
			t.Errorf("TakenFile(%q) = %v", file, !taken)
		}
	}
}

// TestProblemListsInV5 holds that the schemas say where a designer/app/v5 answer keeps problems with a level.
func TestProblemListsInV5(t *testing.T) {
	want := map[string][][]string{
		"Board":          {{"problems"}, {"contents", "board", "problems"}, {"contents", "focus", "problems"}},
		"DesignContents": {{"board", "problems"}, {"focus", "problems"}},
		"Config":         {{"problems"}},
		"Focus":          {{"problems"}},
		"IconList":       {{"refused"}},
		"Block":          nil,
	}
	for kind, paths := range want {
		got, err := contracts.ProblemListsIn(kind)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		sort.Slice(got, func(i, j int) bool { return strings.Join(got[i], "/") < strings.Join(got[j], "/") })
		sort.Slice(paths, func(i, j int) bool { return strings.Join(paths[i], "/") < strings.Join(paths[j], "/") })
		if !reflect.DeepEqual(got, paths) {
			t.Errorf("%s: problems are kept at %v, want %v", kind, got, paths)
		}
	}
}

// TestEveryV5KindWithProblemsIsFound holds that the walk misses no kind whose schema refers to a problem, so a list in a shape it does not follow fails here.
func TestEveryV5KindWithProblemsIsFound(t *testing.T) {
	files, err := filepath.Glob("designer/v5/*.schema.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no designer/v5 schemas: %v", err)
	}
	for _, f := range files {
		name := filepath.Base(f)
		if name == "defs.schema.json" {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		refers := strings.Contains(text, "defs.schema.json#/$defs/problem\"") || strings.Contains(text, "defs.schema.json#/$defs/boardProblem\"") || strings.Contains(text, "defs.schema.json#/$defs/focus\"")
		var kind string
		for _, word := range strings.Split(strings.TrimSuffix(name, ".schema.json"), "-") {
			kind += strings.ToUpper(word[:1]) + word[1:]
		}
		got, err := contracts.ProblemListsIn(kind)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if refers && len(got) == 0 {
			t.Errorf("%s refers to a problem but no list of problems is found in it", kind)
		}
		if !refers && len(got) > 0 {
			t.Errorf("%s has problem lists %v but does not refer to a problem", kind, got)
		}
	}
}

// A step reads its file as json.Unmarshal would, numbers aside: data after the value is refused, and an empty or cut file says what json.Unmarshal says.
func TestUpgradeDecodeRefusesWhatUnmarshalRefuses(t *testing.T) {
	for name, in := range map[string]string{
		"empty":           "",
		"cut":             `{"kind": "Board", "data": {`,
		"cut in a string": `{"kind": "Bo`,
		"a word after":    `{"kind": "Board"} x`,
		"a value after":   `{"kind": "Board"} {}`,
		"a bracket after": `{"kind": "Board"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			var got, want any
			gotErr := contracts.DecodeAsWritten([]byte(in), &got)
			wantErr := json.Unmarshal([]byte(in), &want)
			if gotErr == nil || wantErr == nil {
				t.Fatalf("both must refuse %q: decodeAsWritten gave %v, json.Unmarshal %v", in, gotErr, wantErr)
			}
			if name == "empty" || strings.HasPrefix(name, "cut") {
				if gotErr.Error() != wantErr.Error() {
					t.Fatalf("decodeAsWritten said %q, json.Unmarshal %q", gotErr, wantErr)
				}
			}
		})
	}
}
