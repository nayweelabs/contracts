package reader_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.naywee.com/contracts/v2"
	"go.naywee.com/contracts/v2/reader"
)

// The rules an x-default may name, the one list the marker check reads too (defaults_test.go).
func TestRules(t *testing.T) {
	want := []string{reader.AllWhenAbsent, reader.AmendsBuiltinKind, reader.BandsFromReadings, reader.BoxTextColor, reader.BuiltinOfKind, reader.EarlierRuleValue, reader.ImplementationRoot, reader.IsDefaultFromSet, reader.LinkTypeByEnds, reader.NameOfEntry, reader.NotifyShowByFallback, reader.NotifyUndoPlaceByKind, reader.NotifyUndoTimeFromToast, reader.OutputFromClass, reader.ProjectsInDataFolder, reader.ReasonFromRequires, reader.SendMethodFromInitial}
	if got := reader.Rules(); !slices.Equal(got, want) {
		t.Errorf("rules %v", got)
	}
}

// A Link's type comes from its file first; with none it is about at a finding (D480), else it means what its label meant before types (card KBN-20261225-e185). Moved from designer#762 (definitions TestLinkTypeOf), with the same cases; Designer folds a label with its LabelKey, here lower case stands in for it.
func TestLinkTypeOf(t *testing.T) {
	annotates, traverses := map[string]bool{"related": true, "both": true}, map[string]bool{"calls": true, "both": true}
	for _, c := range []struct {
		name, written, label string
		finding              bool
		typ                  string
		about, flow, bad     bool
	}{
		{"about in the file wins over its label", reader.LinkAbout, "calls", false, reader.LinkAbout, true, false, false},
		{"flow in the file wins over its label", reader.LinkFlow, "related", false, reader.LinkFlow, false, true, false},
		{"an untyped label annotates names is about", "", "Related", false, "", true, false, false},
		{"an untyped label traverses names is flow", "", "CALLS", false, "", false, true, false},
		{"an untyped label in both lists is both, as before", "", "both", false, "", true, true, false},
		{"an untyped label in neither list is neither", "", "mentions", false, "", false, false, false},
		{"a bad type is read as untyped", "sideways", "related", false, "", true, false, true},
		{"a type is matched as written", "About", "mentions", false, "", false, false, true},
		{"an untyped link at a finding is about, whatever its label", "", "mentions", true, reader.LinkAbout, true, false, false},
		{"an untyped link at a finding keeps a traverses label's flow", "", "calls", true, reader.LinkAbout, true, true, false},
		{"flow in the file wins over the default at a finding", reader.LinkFlow, "related", true, reader.LinkFlow, false, true, false},
		{"a bad type at a finding is read as untyped, so about", "sideways", "mentions", true, reader.LinkAbout, true, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := reader.LinkTypeOf(c.written, strings.ToLower(c.label), c.finding, annotates, traverses)
			if got.Type != c.typ || got.About() != c.about || got.Flow() != c.flow || got.Bad != c.bad {
				t.Errorf("got %+v", got)
			}
		})
	}
}

// A finding at either end of a Link touches it.
func TestFindingsTouch(t *testing.T) {
	f := reader.Findings{"Risk": true}
	if !f.Touch("Risk", "Block") || !f.Touch("Block", "Risk") || f.Touch("Block", "Block") {
		t.Error("Touch reads a finding at neither end or misses one")
	}
}

// Each of Designer's rules fills its field from what its code reads (rules.go names the lines): a label from the key its thing is filed under, a rule's field from the entries of its id before it in the same list, send's method from the request's initial one, and the code's root from the project folder; all-when-absent and a rule with nothing to read from leave the field missing.
func TestFillByDesignersRules(t *testing.T) {
	s := testSchema(t, "rules", "https://example.test/reader/rules/rules.schema.json")
	around := reader.Around{ProjectFolder: "/work/app"}
	for _, c := range []struct {
		name, thing, want string
		around            reader.Around
	}{
		{
			"every rule with something to read from",
			`{"metadata":{"id":"a1"},"features":{"edges":{}},"views":[{}],"rules":[{"id":"r1","description":"Risks are red.","given":{},"when":{},"then":{}},{"id":"r1"}],"request":{"initial":{"method":"POST"},"send":{}}}`,
			`{"metadata":{"id":"a1"},"features":{"edges":{"label":"edges"}},"views":[{}],"rules":[{"id":"r1","description":"Risks are red.","given":{},"when":{},"then":{}},{"id":"r1","description":"Risks are red."}],"request":{"initial":{"method":"POST"},"send":{"method":"POST"}},"root":"/work/app"}`,
			around,
		},
		{
			"nothing to read from leaves each field missing",
			`{"metadata":{},"rules":[{"id":"r2"}],"request":{"initial":{},"send":{}}}`,
			`{"metadata":{},"rules":[{"id":"r2"}],"request":{"initial":{},"send":{}}}`,
			reader.Around{},
		},
		{
			"an initial method written empty is still the method send takes, as Designer reads presence",
			`{"request":{"initial":{"method":""},"send":{}}}`,
			`{"request":{"initial":{"method":""},"send":{"method":""}}}`,
			reader.Around{},
		},
		{
			"a new rule, which overrides none, takes no earlier value",
			`{"rules":[{"id":"r2"}],"request":{"send":{}}}`,
			`{"rules":[{"id":"r2"}],"request":{"send":{}},"root":"/work/app"}`,
			around,
		},
		{
			"the earlier entries of an id merge in order, and a later rule takes none from them",
			`{"rules":[{"id":"r1","description":"One.","given":{},"when":{},"then":{}},{"id":"r1","description":"Two."},{"id":"r1"},{"id":"r2","description":"Other.","given":{},"when":{},"then":{}}],"request":{"send":{}}}`,
			`{"rules":[{"id":"r1","description":"One.","given":{},"when":{},"then":{}},{"id":"r1","description":"Two."},{"id":"r1","description":"Two."},{"id":"r2","description":"Other.","given":{},"when":{},"then":{}}],"request":{"send":{}},"root":"/work/app"}`,
			around,
		},
		{
			"a new rule that leaves a part out is not used, so the next of its id is a new rule",
			`{"rules":[{"id":"r3","description":"Half."},{"id":"r3"}],"request":{"send":{}}}`,
			`{"rules":[{"id":"r3","description":"Half."},{"id":"r3"}],"request":{"send":{}},"root":"/work/app"}`,
			around,
		},
		{
			"written fields are kept as written",
			`{"metadata":{"id":"a1","name":"one"},"features":{"edges":{"label":"Edges"}},"views":[{"label":"v","draws":["Block"]}],"rules":[{"id":"r1","description":"Mine."}],"request":{"initial":{"method":"POST"},"send":{"method":"PUT"}},"root":"../app"}`,
			`{"metadata":{"id":"a1","name":"one"},"features":{"edges":{"label":"Edges"}},"views":[{"label":"v","draws":["Block"]}],"rules":[{"id":"r1","description":"Mine."}],"request":{"initial":{"method":"POST"},"send":{"method":"PUT"}},"root":"../app"}`,
			around,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.Fill([]byte(c.thing), nil, c.around)
			if err != nil {
				t.Fatal(err)
			}
			sameJSON(t, got, c.want)
		})
	}
}

// mankit/v7's notify rules give what mankit's code shows (rules.go names the lines): the Undo after Arrange takes its kind's place, and a toast's time only when it is a toast; a word no key maps takes the fallback word's show, then warning's, then standard.
func TestFillByMankitNotifyRules(t *testing.T) {
	appConfig, err := reader.Load("mankit/v7/app-config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	words := testSchema(t, "notify", "https://example.test/reader/notify/notify.schema.json")
	for _, c := range []struct {
		name  string
		s     *reader.Schema
		thing string
		want  map[string]any
	}{
		{"an Undo with no kind is a toast at a toast's place, for a toast's time", appConfig, `{"spec":{}}`,
			map[string]any{"notify.arrange.undo.place": "bottom-right", "notify.arrange.undo.time": "10s"}},
		{"a standard Undo takes the standard place and no time", appConfig, `{"spec":{"notify.arrange.undo.kind":"standard","notify.standard.place":"top-right","notify.toast.time":"45s"}}`,
			map[string]any{"notify.arrange.undo.place": "top-right"}},
		{"a toast Undo takes the toast time set", appConfig, `{"spec":{"notify.toast.time":"45s","notify.toast.place":"top-center"}}`,
			map[string]any{"notify.arrange.undo.place": "top-center", "notify.arrange.undo.time": "45s"}},
		{"an empty kind and place read as their defaults", appConfig, `{"spec":{"notify.arrange.undo.kind":null,"notify.toast.place":null}}`,
			map[string]any{"notify.arrange.undo.place": "bottom-right", "notify.arrange.undo.time": "10s"}},
		{"a question Undo takes the question place and no time", appConfig, `{"spec":{"notify.arrange.undo.kind":"question"}}`,
			map[string]any{"notify.arrange.undo.place": "center"}},
		{"an undo place and time written are kept", appConfig, `{"spec":{"notify.arrange.undo.place":"top-right","notify.arrange.undo.time":"5s"}}`,
			map[string]any{"notify.arrange.undo.place": "top-right", "notify.arrange.undo.time": "5s"}},
		{"another word with nothing set is shown as warning is, standard", words, `{}`,
			map[string]any{"notify.as.dog.show": "standard"}},
		{"another word takes the fallback word's default show", words, `{"notify.as.fallback":"info"}`,
			map[string]any{"notify.as.dog.show": "toast"}},
		{"a fallback word with no show and no default takes warning's show", words, `{"notify.as.fallback":"cat","notify.as.warning.show":"question"}`,
			map[string]any{"notify.as.dog.show": "question"}},
		{"another word's show written is kept", words, `{"notify.as.dog.show":"toast"}`,
			map[string]any{"notify.as.dog.show": "toast"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.s.Fill([]byte(c.thing), nil, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(got, &doc); err != nil {
				t.Fatal(err)
			}
			if spec, ok := doc["spec"].(map[string]any); ok {
				doc = spec
			}
			for _, key := range []string{"notify.arrange.undo.place", "notify.arrange.undo.time", "notify.as.dog.show"} {
				if v, ok := doc[key]; !reflect.DeepEqual(v, c.want[key]) || ok != (c.want[key] != nil) {
					t.Errorf("%s: got %v (there %v), want %v", key, v, ok, c.want[key])
				}
			}
		})
	}
}

// A ConfigList row's missing isDefault is the opposite of its own set (is-default-from-set), in mankit/v6 and v7, and an isDefault written is kept: a full write's row that holds its default says set true and isDefault true.
func TestFillByIsDefaultFromSet(t *testing.T) {
	const list = `{"apiVersion":"naywee/example/app/v3","kind":"ConfigList","source":{"name":"example","app":"example","version":"1.0.0","contract":"v3"},"data":{"file":"/home/ada/.config/naywee/example/config.yaml","rows":[%s]},"errors":[]}`
	const row = `{"key":"queue.wait","value":"30s","redacted":false,"set":%s,"source":"%s","default":"30s","readOnly":false,"help":"how long a change waits"%s}`
	for _, file := range []string{"mankit/v6/config-list.schema.json", "mankit/v7/config-list.schema.json"} {
		s, err := reader.Load(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			name, set, source, isDefault string
			want                         bool
		}{
			{"a row the file sets with no isDefault is not at its default", "true", "file", "", false},
			{"a row the file does not set with no isDefault is at its default", "false", "default", "", true},
			{"a full write's row at its default keeps isDefault true", "true", "file", `,"isDefault":true`, true},
			{"a row set away from its default keeps isDefault false", "true", "file", `,"isDefault":false`, false},
		} {
			t.Run(file+"/"+c.name, func(t *testing.T) {
				got, err := s.Fill([]byte(fmt.Sprintf(list, fmt.Sprintf(row, c.set, c.source, c.isDefault))), nil, reader.Around{})
				if err != nil {
					t.Fatal(err)
				}
				var doc struct {
					Data struct {
						Rows []map[string]any `json:"rows"`
					} `json:"data"`
				}
				if err := json.Unmarshal(got, &doc); err != nil {
					t.Fatal(err)
				}
				if len(doc.Data.Rows) != 1 {
					t.Fatalf("rows: %s", got)
				}
				if v, ok := doc.Data.Rows[0]["isDefault"]; !ok || v != c.want {
					t.Errorf("isDefault: got %v (there %v), want %v", v, ok, c.want)
				}
			})
		}
	}
}

// Value gives a key a patternProperties entry names with that entry's marker, as mankit reads notify.as.<word>.show for any word (card KBN-20261228-d079); a key properties names takes its own marker first, a written value is kept, and a key nothing names reads as none.
func TestValueByMankitNotifyPattern(t *testing.T) {
	appConfig, err := reader.Load("mankit/v7/app-config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, thing, pointer string
		want                 any
		ok                   bool
	}{
		{"another word's show with nothing set is shown as warning is, standard", `{"spec":{}}`, "/spec/notify.as.dog.show", "standard", true},
		{"another word's show takes the fallback word's default show", `{"spec":{"notify.as.fallback":"info"}}`, "/spec/notify.as.dog.show", "toast", true},
		{"a named word's show takes its own default, not the fallback's", `{"spec":{"notify.as.fallback":"question"}}`, "/spec/notify.as.info.show", "toast", true},
		{"another word's show written is kept", `{"spec":{"notify.as.dog.show":"question"}}`, "/spec/notify.as.dog.show", "question", true},
		{"a key no pattern and no properties names reads as none", `{"spec":{}}`, "/spec/notify.dog", nil, false},
		{"a key inside a missing object reads as none", `{}`, "/spec/notify.as.dog.show", nil, false},
		{"another word's show written null reads as missing, so as warning is", `{"spec":{"notify.as.dog.show":null}}`, "/spec/notify.as.dog.show", "standard", true},
		{"a named word's show written null reads as its own default", `{"spec":{"notify.as.info.show":null}}`, "/spec/notify.as.info.show", "toast", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok, err := appConfig.Value([]byte(c.thing), nil, c.pointer, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) || ok != c.ok {
				t.Errorf("%s: got %v (ok %v), want %v (ok %v)", c.pointer, got, ok, c.want, c.ok)
			}
		})
	}
	if _, _, err := appConfig.Value([]byte(`{"spec":{}}`), nil, "spec/notify.as.dog.show", reader.Around{}); err == nil {
		t.Error("a pointer that does not start with / gives no error")
	}
}

// Value reads a pattern key in a list entry and in a nested object, a key the pointer writes escaped, and an older thing through its step; a list index with a leading zero is a malformed pointer (RFC 6901).
func TestValueByPointer(t *testing.T) {
	s := testSchema(t, "pattern", "https://example.test/reader/pattern/pattern.schema.json")
	for _, c := range []struct {
		name, thing, pointer string
		want                 any
		ok                   bool
	}{
		{"a pattern key in a list entry takes its default", `{"rows":[{"name":"a"},{"name":"b"}]}`, "/rows/1/size.wide", "small", true},
		{"a pattern key in a missing list entry reads as none", `{"rows":[{"name":"a"}]}`, "/rows/1/size.wide", nil, false},
		{"a key with / is asked as ~1", `{"paths":{}}`, "/paths/a~1b", "open", true},
		{"a key with ~ is asked as ~0", `{"paths":{}}`, "/paths/x~0y", "open", true},
		{"a key with / written is kept", `{"paths":{"a/b":"shut"}}`, "/paths/a~1b", "shut", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok, err := s.Value([]byte(c.thing), nil, c.pointer, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) || ok != c.ok {
				t.Errorf("%s: got %v (ok %v), want %v (ok %v)", c.pointer, got, ok, c.want, c.ok)
			}
		})
	}
	for _, pointer := range []string{"/rows/01/size.wide", "/rows/-1/size.wide", "/rows/+0/size.wide"} {
		if _, _, err := s.Value([]byte(`{"rows":[{"name":"a"},{"name":"b"}]}`), nil, pointer, reader.Around{}); err == nil {
			t.Errorf("%s: a list index that is no canonical number gives no error", pointer)
		}
	}

	t.Run("an older thing is read through its step", func(t *testing.T) {
		problem, err := reader.Load("problem/v3/problem.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		old, err := contracts.FS.ReadFile("problem/v2/samples/problem.json")
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			pointer string
			want    any
			ok      bool
		}{
			{"/apiVersion", "naywee/contracts/problem/v3", true},
			{"/at/0/line", json.Number("3"), true},
		} {
			got, ok, err := problem.Value(old, contracts.UpgradeProblemV3, c.pointer, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) || ok != c.ok {
				t.Errorf("%s: got %#v (ok %v), want %#v (ok %v)", c.pointer, got, ok, c.want, c.ok)
			}
		}
	})
}

// Fill and Full make no key from a patternProperties entry, as no one asked for one: mankit/v7 app-config's notify.as.<word>.show is filled for its five named words only.
func TestFillMakesNoPatternKey(t *testing.T) {
	appConfig, err := reader.Load("mankit/v7/app-config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	named := []string{"notify.as.error.show", "notify.as.info.show", "notify.as.question.show", "notify.as.success.show", "notify.as.warning.show"}
	thing := []byte(`{"spec":{"notify.as.fallback":"info"}}`)
	filled, err := appConfig.Fill(thing, nil, reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct{ Spec map[string]any }
	if err := json.Unmarshal(filled, &doc); err != nil {
		t.Fatal(err)
	}
	var shows []string
	for key := range doc.Spec {
		if strings.HasPrefix(key, "notify.as.") && strings.HasSuffix(key, ".show") {
			shows = append(shows, key)
		}
	}
	slices.Sort(shows)
	if !slices.Equal(shows, named) {
		t.Errorf("Fill gives the shows %v, want %v", shows, named)
	}
	fields, err := appConfig.Full(thing, reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fields {
		if key := strings.TrimPrefix(f.Pointer, "/spec/"); strings.HasPrefix(key, "notify.as.") && strings.HasSuffix(key, ".show") && !slices.Contains(named, key) {
			t.Errorf("Full gives %s, which no one asked for", f.Pointer)
		}
	}
}

// From designer/v9 a new rule without when holds always (design 5.3), so Designer uses it and a later entry of its id that writes only then reads the first one's description and given; designer/v8 does not use such a rule, so the later entry is a new rule that reads none.
func TestFillByDesignerV9RulesUseANewRuleWithoutWhen(t *testing.T) {
	for _, c := range []struct {
		name, schema, thing, want string
	}{
		{
			"designer/v9: the override reads the first rule's description and given, and when stays missing, always",
			"designer/v9/definitions-file.schema.json",
			`{"spec":{"rules":[{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"}},{"id":"shelves-roomy","then":{"looks":"ticked"}}]}}`,
			`{"spec":{"rules":[{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"}},{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"ticked"}}]}}`,
		},
		{
			"designer/v8: the first rule is not used, so the next of its id reads none",
			"designer/v8/definitions-file.schema.json",
			`{"spec":{"rules":[{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":{"kind":"Group"},"then":{"looks":"quiet"}},{"id":"shelves-roomy","then":{"looks":"ticked"}}]}}`,
			`{"spec":{"rules":[{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":{"kind":"Group"},"then":{"looks":"quiet"}},{"id":"shelves-roomy","then":{"looks":"ticked"}}]}}`,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, err := reader.Load(c.schema)
			if err != nil {
				t.Fatal(err)
			}
			got, err := s.Fill([]byte(c.thing), nil, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(got, &doc); err != nil {
				t.Fatal(err)
			}
			spec, _ := doc["spec"].(map[string]any)
			rules, err := json.Marshal(map[string]any{"spec": map[string]any{"rules": spec["rules"]}})
			if err != nil {
				t.Fatal(err)
			}
			sameJSON(t, rules, c.want)
		})
	}
}

// A notify.arrange.undo.place written null reads as missing, as mankit/v7 app-config says, so Fill gives it NotifyUndoPlaceByKind's value: a toast's place.
func TestFillGivesANullNotifyUndoPlaceItsRule(t *testing.T) {
	appConfig, err := reader.Load("mankit/v7/app-config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := appConfig.Fill([]byte(`{"spec":{"notify.arrange.undo.place":null}}`), nil, reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Spec map[string]any `json:"spec"`
	}
	if err := json.Unmarshal(got, &doc); err != nil {
		t.Fatal(err)
	}
	if v := doc.Spec["notify.arrange.undo.place"]; v != "bottom-right" {
		t.Errorf("notify.arrange.undo.place: got %v, want bottom-right", v)
	}
}

// A key written null in mankit/v7 app-config reads as missing: Fill and Value give its default, and Full gives the default to write in the null's place.
func TestNullKeyReadsAsMissingInMankitV7(t *testing.T) {
	appConfig, err := reader.Load("mankit/v7/app-config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	thing := []byte(`{"spec":{"notify.toast.time":null}}`)
	got, err := appConfig.Fill(thing, nil, reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Spec map[string]any `json:"spec"`
	}
	if err := json.Unmarshal(got, &doc); err != nil {
		t.Fatal(err)
	}
	if v := doc.Spec["notify.toast.time"]; v != "10s" {
		t.Errorf("Fill: notify.toast.time got %v, want 10s", v)
	}
	if v, ok, err := appConfig.Value(thing, nil, "/spec/notify.toast.time", reader.Around{}); err != nil || !ok || v != "10s" {
		t.Errorf("Value: got %v (ok %v, err %v), want 10s", v, ok, err)
	}
	fields, err := appConfig.Full(thing, reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(fields, func(f reader.Field) bool { return f.Pointer == "/spec/notify.toast.time" })
	if i < 0 || fields[i].Value != "10s" {
		t.Errorf("Full: got %v, want /spec/notify.toast.time 10s", fields)
	}
}

// In mankit/v7 app-config a set to null takes the key out, and a key written null inside the value set reads as missing, so neither changes a config where the key is missing.
func TestChangesReadsANullSetAsMissingInMankitV7(t *testing.T) {
	appConfig, err := reader.Load("mankit/v7/app-config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, pointer string
		value         any
	}{
		{"a set to null", "/spec/notify.toast.time", json.RawMessage(`null`)},
		{"a map with a null key", "/spec", map[string]any{"notify.toast.time": nil}},
	} {
		t.Run(c.name, func(t *testing.T) {
			changed, err := appConfig.Changes([]byte(`{"spec":{}}`), nil, c.pointer, c.value, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			if changed {
				t.Errorf("Changes %s to %v: got true, want false", c.pointer, c.value)
			}
		})
	}
}

// designer/v9 app-config reads an empty (null) projects, and a project's empty sample, as left out: projects reads as none, and no null is kept.
func TestNullProjectsReadsAsMissingInDesignerV9(t *testing.T) {
	appConfig, err := reader.Load("designer/v9/app-config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, thing, pointer string }{
		{"projects", `{"spec":{"projects":null}}`, "/spec/projects"},
		{"a project's sample", `{"spec":{"projects":[{"name":"shop","path":"/home/ada/src/shop","sample":null}]}}`, "/spec/projects/0/sample"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if v, ok, err := appConfig.Value([]byte(c.thing), nil, c.pointer, reader.Around{}); err != nil || ok {
				t.Errorf("Value: got %v (ok %v, err %v), want none", v, ok, err)
			}
			got, err := appConfig.Fill([]byte(c.thing), nil, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(got, []byte("null")) {
				t.Errorf("Fill kept a null: %s", got)
			}
		})
	}
}

// A schema that gives null its own meaning keeps a null as written: in designer/v9 defs' written, a before of null says the file was not there.
func TestNullIsKeptWhereTheSchemaGivesItAMeaning(t *testing.T) {
	written, err := reader.Load("designer/v9/defs.schema.json#/$defs/written")
	if err != nil {
		t.Fatal(err)
	}
	thing := []byte(`{"event":"created","file":"design.yml","before":null,"after":"` + strings.Repeat("a", 64) + `"}`)
	if v, ok, err := written.Value(thing, nil, "/before", reader.Around{}); err != nil || !ok || v != nil {
		t.Errorf("Value: got %v (ok %v, err %v), want null", v, ok, err)
	}
	got, err := written.Fill(thing, nil, reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(got, &doc); err != nil {
		t.Fatal(err)
	}
	if v, ok := doc["before"]; !ok || v != nil {
		t.Errorf("Fill: before got %v (there %v), want null: %s", v, ok, got)
	}
}

// designer/v9's enabled merges by id like the other parts (design 5.8), the latest entry that writes it winning: an entry that writes only enabled: false after the rule switches it off and keeps its parts, a later entry that leaves it out stays off, and a switch written above the rule it names is a new rule that is not used, so the rule below reads no enabled, on.
func TestFillByDesignerV9RulesSwitchOffByEnabled(t *testing.T) {
	for _, c := range []struct{ name, thing, want string }{
		{
			"a switch after the rule reads as off and keeps its parts",
			`{"spec":{"rules":[{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"}},{"id":"shelves-roomy","enabled":false}]}}`,
			`{"spec":{"rules":[{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"}},{"id":"shelves-roomy","enabled":false,"description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"}}]}}`,
		},
		{
			"an off rule stays off under a later entry that leaves enabled out",
			`{"spec":{"rules":[{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"},"enabled":false},{"id":"shelves-roomy","given":["Shelf"]}]}}`,
			`{"spec":{"rules":[{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"},"enabled":false},{"id":"shelves-roomy","enabled":false,"description":"A shelf group keeps wide air.","given":["Shelf"],"then":{"looks":"quiet"}}]}}`,
		},
		{
			"the latest entry that writes enabled wins",
			`{"spec":{"rules":[{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"}},{"id":"shelves-roomy","enabled":false},{"id":"shelves-roomy","enabled":true}]}}`,
			`{"spec":{"rules":[{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"}},{"id":"shelves-roomy","enabled":false,"description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"}},{"id":"shelves-roomy","enabled":true,"description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"}}]}}`,
		},
		{
			"a switch above the rule it names does nothing: the rule below reads no enabled, on",
			`{"spec":{"rules":[{"id":"shelves-roomy","enabled":false},{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"}}]}}`,
			`{"spec":{"rules":[{"id":"shelves-roomy","enabled":false},{"id":"shelves-roomy","description":"A shelf group keeps wide air.","given":["Group"],"then":{"looks":"quiet"}}]}}`,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, err := reader.Load("designer/v9/definitions-file.schema.json")
			if err != nil {
				t.Fatal(err)
			}
			got, err := s.Fill([]byte(c.thing), nil, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(got, &doc); err != nil {
				t.Fatal(err)
			}
			spec, _ := doc["spec"].(map[string]any)
			rules, err := json.Marshal(map[string]any{"spec": map[string]any{"rules": spec["rules"]}})
			if err != nil {
				t.Fatal(err)
			}
			sameJSON(t, rules, c.want)
		})
	}
}

// designer/v8's and v9's rules that fill from the built-in tables beside their schemas (builtins.json), the file itself, the readings and the machine give what Designer gives; a field nothing gives a value for stays missing.
func TestFillByDesignerV8V9Builtins(t *testing.T) {
	readings := map[string]any{
		"hexagon": map[string]any{"inside": []any{"domain"}, "boundary": []any{"port"}, "adapter": []any{}, "outside": []any{}},
	}
	cases := []struct {
		name, schema, thing string
		around              reader.Around
		want                map[string]string
	}{
		{
			"a definitions file: a schema without a class amends its built-in kind, one with a class is the whole kind",
			"designer/v8/definitions-file.schema.json",
			`{"spec":{"schemas":{"Block":{},"Blocker":{},"Open":{"label":"Undecided"},"Group":{"output":{"columns":["id"]}},"Adr":{"class":"document","properties":[],"namePrefix":"ADX"},"Risk":{"class":"document","label":"R","properties":[],"namePrefix":"RSX"},"Loan":{"class":"document","label":"Loan","properties":[],"namePrefix":"LON"},"Shelf":{"class":"action","label":"Shelf","properties":[],"namePrefix":"SHF"}},
			"sections":{"look":{"label":"Look"},"loan":{"label":"Loan"},"ends":{"label":"Ends"}},
			"features":{"loans":{"requires":["Loan","Book","Block","Cover"],"type":"check"},"books":{"requires":["Book"],"type":"check","whenUndefined":"invisible"},"blocks":{"requires":["Block"],"type":"check"},"always":{"requires":[],"type":"check"}}}}`,
			reader.Around{},
			map[string]string{
				"/spec/schemas/Block/class":        ``,
				"/spec/schemas/Open/class":         ``,
				"/spec/schemas/Block/namePrefix":   `"BLK"`,
				"/spec/schemas/Block/meaning":      `"a part of the system itself"`,
				"/spec/schemas/Block/sections":     `["values","contract","tags","flows","code","links","source"]`,
				"/spec/schemas/Block/properties/0": `{"presentation":"caption-multi","required":false}`,
				"/spec/schemas/Open/namePrefix":    `"OPN"`,
				"/spec/schemas/Blocker/namePrefix": `"BKR"`,
				"/spec/schemas/Blocker/order":      `6`,
				"/spec/schemas/Open/properties/2":  `{"presentation":"note-text","required":false}`,
				"/spec/schemas/Group/output":       `{"columns":["id"]}`,
				"/spec/schemas/Group/properties":   `[{"presentation":"order-text","required":false},{"presentation":"group-group","required":false},{"presentation":"look-look","required":false}]`,
				"/spec/schemas/Group/label":        `"Group"`,
				"/spec/schemas/Adr/meaning":        ``,
				"/spec/schemas/Adr/sections":       ``,
				"/spec/schemas/Adr/order":          `6`,
				"/spec/schemas/Block/label":        `"Building block"`,
				"/spec/schemas/Open/label":         `"Undecided"`,
				"/spec/schemas/Adr/label":          `"Adr"`,
				"/spec/schemas/Shelf/label":        `"Shelf"`,
				"/spec/schemas/Block/order":        `7`,
				"/spec/schemas/Block/output":       `{"columns":["id","title","place.group","place.role","status"],"wide":["code.service","code.implements"]}`,
				"/spec/schemas/Risk/order":         `2`,
				"/spec/schemas/Risk/output":        `{"columns":["id","title","status","severity"]}`,
				"/spec/schemas/Loan/order":         ``,
				"/spec/schemas/Loan/output":        `{"columns":["id","title","status","severity"]}`,
				"/spec/schemas/Shelf/output":       `{"columns":["id","title"]}`,
				"/spec/sections/look/icon":         `"screen"`,
				"/spec/sections/loan/icon":         ``,
				"/spec/sections/ends/icon":         ``,
				"/spec/features/loans/reason":      `"needs Book, Cover, which this design does not declare"`,
				"/spec/features/books/reason":      ``,
				"/spec/features/blocks/reason":     ``,
				"/spec/features/always/reason":     ``,
			},
		},
		{
			"a whole kind on a built-in key inherits nothing of the built-in kind (Fill does not validate, so its missing namePrefix is read too)",
			"designer/v8/definitions-file.schema.json",
			`{"spec":{"schemas":{"Adr":{"class":"document","properties":[]}}}}`,
			reader.Around{},
			map[string]string{
				"/spec/schemas/Adr/class":      `"document"`,
				"/spec/schemas/Adr/namePrefix": ``,
				"/spec/schemas/Adr/meaning":    ``,
				"/spec/schemas/Adr/sections":   ``,
				"/spec/schemas/Adr/properties": `[]`,
				"/spec/schemas/Adr/label":      `"Adr"`,
			},
		},
		{
			"a design file",
			"designer/v8/design-file.schema.json",
			`{"kind":"Design","spec":{"implementation":{},"board":{"display":{},"ui":{"node":{"block":{},"risk":{},"default":{"parts":["title"]}}}}}}`,
			reader.Around{Readings: readings, ProjectFolder: "/work/app"},
			map[string]string{
				"/spec/implementation/root":         `"/work/app"`,
				"/spec/board/display/hexagon":       `[{"label":"Core","roles":["domain"],"arc":"full"},{"label":"Ports","roles":["port"],"arc":"full"},{"label":"Adapters","roles":[],"arc":"full"}]`,
				"/spec/board/ui/node/block/parts":   `["start","trace","severity","status","icon","title","labels","caption","tags","code","findings"]`,
				"/spec/board/ui/node/risk/parts":    `["title"]`,
				"/spec/board/ui/node/default/parts": `["title"]`,
			},
		},
		{
			"a design file whose ui.node kinds are written in mixed case, which Designer folds to lowercase, and whose default lists tags, taken as written",
			"designer/v8/design-file.schema.json",
			`{"kind":"Design","spec":{"board":{"ui":{"node":{"Block":{},"Risk":{},"Default":{"parts":["tags","title"]}}}}}}`,
			reader.Around{},
			map[string]string{
				"/spec/board/ui/node/Block/parts":   `["start","trace","severity","status","icon","title","labels","caption","tags","code","findings"]`,
				"/spec/board/ui/node/Risk/parts":    `["tags","title"]`,
				"/spec/board/ui/node/Default/parts": `["tags","title"]`,
			},
		},
		{
			"a design file with NW_IMPL_ROOT and no readings",
			"designer/v8/design-file.schema.json",
			`{"kind":"Design","spec":{"implementation":{},"board":{"display":{},"ui":{"node":{"risk":{}}}}}}`,
			reader.Around{ProjectFolder: "/work/app", ImplRoot: " /impl "},
			map[string]string{
				"/spec/implementation/root":      `"/impl"`,
				"/spec/board/display/hexagon":    ``,
				"/spec/board/ui/node/risk/parts": `["severity","status","icon","title","labels","tags"]`,
			},
		},
		{
			"a look whose style label has no colour, which inherits the box's text colour, so nothing fills it on purpose",
			"designer/v8/look-file.schema.json",
			`{"spec":{"label":{"text":"\"decided\""}}}`,
			reader.Around{},
			map[string]string{"/spec/label/color": ``},
		},
		{
			"a markers rule without via, which counts by link type, so nothing fills it",
			"designer/v8/markers-file.schema.json",
			`{"spec":{"markers":[{}]}}`,
			reader.Around{Readings: readings},
			map[string]string{"/spec/markers/0/via": ``},
		},
		{
			"an app config",
			"designer/v8/app-config.schema.json",
			`{"spec":{}}`,
			reader.Around{DataFolder: "/data/designer"},
			map[string]string{"/spec/projects_home": `"/data/designer/projects"`},
		},
		{
			"an app config with no data folder",
			"designer/v8/app-config.schema.json",
			`{"spec":{}}`,
			reader.Around{},
			map[string]string{"/spec/projects_home": ``},
		},
	}
	for _, v := range []string{"v8", "v9", "v10alpha1"} {
		for _, c := range cases {
			t.Run(v+"/"+c.name, func(t *testing.T) {
				s, err := reader.Load(strings.Replace(c.schema, "designer/v8/", "designer/"+v+"/", 1))
				if err != nil {
					t.Fatal(err)
				}
				got, err := s.Fill([]byte(c.thing), nil, c.around)
				if err != nil {
					t.Fatal(err)
				}
				var doc any
				if err := json.Unmarshal(got, &doc); err != nil {
					t.Fatal(err)
				}
				for pointer, want := range c.want {
					v, ok := doc, true
					for _, token := range strings.Split(pointer, "/")[1:] {
						switch at := v.(type) {
						case map[string]any:
							v, ok = at[token]
						case []any:
							i, err := strconv.Atoi(token)
							ok = err == nil && i < len(at)
							if ok {
								v = at[i]
							}
						default:
							ok = false
						}
						if !ok {
							break
						}
					}
					if want == "" {
						if ok {
							t.Errorf("%s: got %v, want it missing", pointer, v)
						}
						continue
					}
					var w any
					if err := json.Unmarshal([]byte(want), &w); err != nil {
						t.Fatal(err)
					}
					if !ok || !reflect.DeepEqual(v, w) {
						t.Errorf("%s: got %v (there %v), want %s", pointer, v, ok, want)
					}
				}
			})
		}
	}
}

// A style label's missing colour reads as inherit (box-text-color fills nothing): two missing colours are the same, taking out a missing one changes nothing, and a colour written out is never the same as inherit.
func TestBoxTextColorReadsAsInherit(t *testing.T) {
	s, err := reader.Load("designer/v8/look-file.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	missing := []byte(`{"spec":{"label":{"text":"\"decided\""}}}`)
	written := []byte(`{"spec":{"label":{"text":"\"decided\"","color":"ink"}}}`)
	if same, err := s.Same(missing, missing, reader.Around{}); err != nil || !same {
		t.Errorf("two missing colours: same %v, %v; want the same", same, err)
	}
	if same, err := s.Same(missing, written, reader.Around{}); err != nil || same {
		t.Errorf("missing against ink: same %v, %v; want different", same, err)
	}
	if changes, err := s.Changes(missing, nil, "/spec/label/color", nil, reader.Around{}); err != nil || changes {
		t.Errorf("taking out a missing colour: changes %v, %v; want none", changes, err)
	}
	if changes, err := s.Changes(missing, nil, "/spec/label/color", "ink", reader.Around{}); err != nil || !changes {
		t.Errorf("writing ink: changes %v, %v; want a change", changes, err)
	}
}

// Whether a schema writes its class is what it means (Designer's amendment): Full gives a schema written without one no class, and the amendment is never the same as the entry with the built-in class written, which is a whole kind.
func TestAnAmendmentKeepsItsClassUnwritten(t *testing.T) {
	s, err := reader.Load("designer/v8/definitions-file.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	amendment := []byte(`{"spec":{"schemas":{"Block":{}}}}`)
	whole := []byte(`{"spec":{"schemas":{"Block":{"class":"action"}}}}`)
	fields, err := s.Full(amendment, reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	label := false
	for _, f := range fields {
		if f.Pointer == "/spec/schemas/Block/class" {
			t.Errorf("Full gives the amendment the class %v; want none", f.Value)
		}
		label = label || f.Pointer == "/spec/schemas/Block/label" && f.Value == "Building block"
	}
	if !label {
		t.Errorf("Full gives the amendment no label Building block: %v", fields)
	}
	if same, err := s.Same(amendment, whole, reader.Around{}); err != nil || same {
		t.Errorf("the amendment against the whole kind: same %v, %v; want different", same, err)
	}
}
