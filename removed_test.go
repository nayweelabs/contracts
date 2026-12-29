package contracts_test

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.naywee.com/contracts/v2/internal/jsonptr"
)

// removedKey is the note at the root of a new settings major for each key the major before it had and it drops, keyed by the dropped key's dotted name (CT-RULE-1, D887).
const removedKey = "x-nw-removed"

// Each <app>/config/vN, N above 1, keeps every key of <app>/config/vN-1, as a key of its own or with its x-nw-removed note (D887), so config check can name what takes a dropped key's place.
func TestNewConfigMajorKeepsEveryKeyOrItsNote(t *testing.T) {
	folders, _ := filepath.Glob(filepath.Join("*", "config", "v*"))
	majors := map[string][]int{}
	for _, f := range folders {
		if n, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(f), "v")); err == nil {
			app := filepath.Dir(filepath.Dir(f))
			majors[app] = append(majors[app], n)
		}
	}
	for _, app := range sortedNames(majors) {
		for _, n := range majors[app] {
			if n == 1 {
				continue
			}
			older := filepath.Join(app, "config", "v"+strconv.Itoa(n-1), "config"+schemaSuffix)
			newer := filepath.Join(app, "config", "v"+strconv.Itoa(n), "config"+schemaSuffix)
			for _, p := range removedProblems(older, readJSON(t, older), newer, readJSON(t, newer), "config/v"+strconv.Itoa(n)) {
				t.Error(p)
			}
		}
	}
}

// removedProblems is every key of the older settings schema that the newer one, in its folder such as config/v2, neither has nor notes in x-nw-removed, and every note not of the form { by, in } with in that folder.
func removedProblems(olderFile string, older any, newerFile string, newer any, folder string) []string {
	var problems []string
	notes := map[string]any{}
	if v, ok := newer.(map[string]any)[removedKey]; ok {
		if notes, ok = v.(map[string]any); !ok {
			problems = append(problems, fmt.Sprintf("%s#/%s: it is not a map of dropped keys", newerFile, removedKey))
		}
	}
	for _, key := range sortedNames(notes) {
		note, ok := notes[key].(map[string]any)
		by, byText := note["by"].(string)
		in, inText := note["in"].(string)
		at := newerFile + "#/" + removedKey + "/" + jsonptr.Escape(key)
		switch {
		case !ok || len(note) != 2 || !byText || by == "" || !inText:
			problems = append(problems, fmt.Sprintf("%s: a note is { by, in } and nothing else", at))
		case in != folder:
			problems = append(problems, fmt.Sprintf("%s: in is %q, not the folder %s that drops the key", at, in, folder))
		}
	}
	kept := settingsKeys(newer)
	for _, key := range sortedNames(settingsKeys(older)) {
		if _, noted := notes[key]; !kept[key] && !noted {
			problems = append(problems, fmt.Sprintf("%s: the key %q of %s is gone without its %s note", newerFile, key, olderFile, removedKey))
		}
	}
	return problems
}

// settingsKeys is every key a settings file's spec names, dot and all, through allOf and $ref within the file; a $ref into another folder is that folder's keys, checked there.
func settingsKeys(doc any) map[string]bool {
	keys := map[string]bool{}
	var collect func(node any)
	collect = func(node any) {
		n, _ := node.(map[string]any)
		if properties, ok := n["properties"].(map[string]any); ok {
			for name := range properties {
				keys[name] = true
			}
		}
		if all, ok := n["allOf"].([]any); ok {
			for _, part := range all {
				collect(part)
			}
		}
		if ref, ok := n["$ref"].(string); ok && strings.HasPrefix(ref, "#") {
			if target, found, err := jsonptr.At(doc, ref[1:]); err == nil && found {
				collect(target)
			}
		}
	}
	spec, _, _ := jsonptr.At(doc, "/properties/spec")
	collect(spec)
	return keys
}

// removedCase is the problems of testdata/removed/<name>/v2.schema.json, an invented app's config/v2, against v1.schema.json beside it.
func removedCase(t *testing.T, name string) []string {
	t.Helper()
	dir := filepath.Join("testdata", "removed", name)
	older, newer := filepath.Join(dir, "v1"+schemaSuffix), filepath.Join(dir, "v2"+schemaSuffix)
	return removedProblems(older, readJSON(t, older), newer, readJSON(t, newer), "config/v2")
}

func TestRemovedCheckPassesAMajorThatNotesEveryDroppedKey(t *testing.T) {
	wantProblems(t, removedCase(t, "good"))
}

func TestRemovedCheckRefusesADroppedKeyWithoutItsNote(t *testing.T) {
	wantProblems(t, removedCase(t, "no-note"), []string{`the key "serve.open"`, "without its x-nw-removed note"})
}

func TestRemovedCheckRefusesANoteOfAnotherForm(t *testing.T) {
	wantProblems(t, removedCase(t, "bad-note"),
		[]string{"#/x-nw-removed/serve.open:", "{ by, in }"},
		[]string{"#/x-nw-removed/size:", `in is "v2", not the folder config/v2`},
	)
}
