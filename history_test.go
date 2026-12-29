package contracts_test

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// historyKey is CT-RULE-7's list of a changed default's old values, each { version, value }.
const historyKey = "x-nw-default-history"

// historyMost is how many old defaults CT-RULE-7 keeps per field.
const historyMost = 3

var (
	plainVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	releaseTag   = regexp.MustCompile(`^v((0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*))$`)
)

// Every x-nw-default-history entry names a released contracts version, and one added since the latest tag names that tag (D884), so on main before the release is tagged no entry names a version that was never released or one older than the release it came after.
// It reads the repository's tags, so the checkout keeps them (fetch-depth: 0 in ci.yml and release.yml).
func TestDefaultHistoryNamesTheLatestTag(t *testing.T) {
	var released []string
	for _, dir := range versionDirs(t) {
		files, _ := filepath.Glob(filepath.Join(dir, "*"+schemaSuffix))
		for _, path := range files {
			doc := readJSON(t, path)
			if !holdsHistory(doc) {
				continue
			}
			// The tags are read once a file holds a history, so a checkout without them fails only when there is a history to check.
			if released == nil {
				if released = releasedVersions(gitLines(t, "tag", "--list", "v*")); len(released) == 0 {
					t.Fatal("no release tags vX.Y.Z in this checkout; it needs every tag (fetch-depth: 0)")
				}
			}
			latest := "v" + released[0]
			for _, p := range historyProblems(path, doc, docAtTag(t, latest, path), released) {
				t.Error(p)
			}
		}
	}
}

// releasedVersions is every release tag vX.Y.Z as X.Y.Z, newest first; a candidate vX.Y.Z-rc.N is never a release (V-8).
func releasedVersions(tags []string) []string {
	var versions []string
	for _, tag := range tags {
		if m := releaseTag.FindStringSubmatch(tag); m != nil {
			versions = append(versions, m[1])
		}
	}
	slices.SortFunc(versions, func(a, b string) int {
		as, bs := strings.Split(a, "."), strings.Split(b, ".")
		for i := range as {
			x, _ := strconv.Atoi(as[i])
			y, _ := strconv.Atoi(bs[i])
			if x != y {
				return y - x
			}
		}
		return 0
	})
	return versions
}

func gitLines(t *testing.T, args ...string) []string {
	t.Helper()
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return strings.Fields(string(out))
}

// docAtTag is the file at path as the tag has it, or nil when the tag has no such file.
func docAtTag(t *testing.T, tag, path string) any {
	t.Helper()
	object := tag + ":" + filepath.ToSlash(path)
	if exec.Command("git", "cat-file", "-e", object).Run() != nil {
		return nil
	}
	out, err := exec.Command("git", "show", object).Output()
	if err != nil {
		t.Fatalf("git show %s: %v", object, err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("%s: %v", object, err)
	}
	return doc
}

func holdsHistory(doc any) bool {
	found := false
	walkHistory(doc, "", func(string, any) { found = true })
	return found
}

// walkHistory calls found with the JSON pointer and value of every x-nw-default-history in doc.
func walkHistory(doc any, pointer string, found func(pointer string, history any)) {
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	switch v := doc.(type) {
	case map[string]any:
		for _, key := range sortedNames(v) {
			if key == historyKey {
				found(pointer, v[key])
				continue
			}
			walkHistory(v[key], pointer+"/"+escape.Replace(key), found)
		}
	case []any:
		for i, item := range v {
			walkHistory(item, pointer+"/"+strconv.Itoa(i), found)
		}
	}
}

// historyProblems is every place the schema doc at file breaks D884 or CT-RULE-7's history shape: old is the same file at the latest tag, nil when it has none, and released is every released version, newest first.
// An entry is added since the latest tag when the field's history there does not hold it.
func historyProblems(file string, doc, old any, released []string) []string {
	before := map[string][]any{}
	walkHistory(old, "", func(pointer string, history any) {
		before[pointer], _ = history.([]any)
	})
	var problems []string
	walkHistory(doc, "", func(pointer string, history any) {
		at := file + "#" + pointer + "/" + historyKey
		entries, ok := history.([]any)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: it is not a list", at))
			return
		}
		if len(entries) > historyMost {
			problems = append(problems, fmt.Sprintf("%s: it keeps %d entries, at most %d", at, len(entries), historyMost))
		}
		for i, e := range entries {
			entry, ok := e.(map[string]any)
			_, hasValue := entry["value"]
			version, _ := entry["version"].(string)
			if !ok || len(entry) != 2 || !hasValue || version == "" {
				problems = append(problems, fmt.Sprintf("%s/%d: an entry is { version, value } and nothing else", at, i))
				continue
			}
			switch {
			case !plainVersion.MatchString(version):
				problems = append(problems, fmt.Sprintf("%s/%d: the version %q is not a plain X.Y.Z", at, i, version))
			case !slices.Contains(released, version):
				problems = append(problems, fmt.Sprintf("%s/%d: the version %s is not a released tag", at, i, version))
			case version != released[0] && !slices.ContainsFunc(before[pointer], func(o any) bool { return reflect.DeepEqual(o, e) }):
				problems = append(problems, fmt.Sprintf("%s/%d: the entry is added since v%s, so its version is %s, not %s", at, i, released[0], released[0], version))
			}
		}
	})
	return problems
}

// historyReleased is the invented release list the testdata/history cases are judged against, newest first.
var historyReleased = []string{"2.43.2", "2.43.1", "2.42.0"}

// historyCase is the problems of testdata/history/<name>/new.schema.json, judged against old.schema.json beside it when there is one.
func historyCase(t *testing.T, name string) []string {
	t.Helper()
	dir := filepath.Join("testdata", "history", name)
	var old any
	if files, _ := filepath.Glob(filepath.Join(dir, "old"+schemaSuffix)); len(files) == 1 {
		old = readJSON(t, files[0])
	}
	file := filepath.Join(dir, "new"+schemaSuffix)
	return historyProblems(file, readJSON(t, file), old, historyReleased)
}

func TestHistoryCheckPassesAGoodHistory(t *testing.T) {
	wantProblems(t, historyCase(t, "good"))
}

func TestHistoryCheckPassesANewFileWhoseEntriesNameTheLatestTag(t *testing.T) {
	wantProblems(t, historyCase(t, "new-file"))
}

func TestHistoryCheckRefusesAnAddedEntryOlderThanTheLatestTag(t *testing.T) {
	wantProblems(t, historyCase(t, "not-latest"), []string{"#/properties/theme/x-nw-default-history/0:", "added since v2.43.2", "not 2.43.1"})
}

func TestHistoryCheckRefusesAVersionThatWasNeverReleased(t *testing.T) {
	wantProblems(t, historyCase(t, "not-released"), []string{"#/properties/theme/x-nw-default-history/1:", "2.44.0 is not a released tag"})
}

func TestHistoryCheckRefusesMoreThanThreeEntries(t *testing.T) {
	wantProblems(t, historyCase(t, "too-many"), []string{"#/properties/theme/x-nw-default-history:", "keeps 4 entries, at most 3"})
}

func TestHistoryCheckRefusesAnEntryOfAnotherShape(t *testing.T) {
	wantProblems(t, historyCase(t, "bad-entry"),
		[]string{"#/properties/theme/x-nw-default-history/0:", "{ version, value }"},
		[]string{"#/properties/theme/x-nw-default-history/1:", "{ version, value }"},
		[]string{"#/properties/theme/x-nw-default-history/2:", `"v2.43.2" is not a plain X.Y.Z`},
		[]string{"#/properties/size/x-nw-default-history:", "is not a list"},
	)
}
