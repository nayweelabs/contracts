package contracts_test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.naywee.com/contracts/v2"
)

// versionNames is the schema file that is the one home of a contract version's name and the apiVersion forms built on it (CT-RULE-1).
const versionNames = "apiversion/v3/version.schema.json"

// The Go forms and the schema's definitions are the same rule: each definition's pattern is the one built from VersionForm, so the two can never drift.
func TestVersionFormsAreTheSchemaDefinitions(t *testing.T) {
	defs := readJSON(t, versionNames).(map[string]any)["$defs"].(map[string]any)
	for name, want := range map[string]string{
		"version":          "^" + contracts.VersionForm + "$",
		"apiVersion":       "^" + contracts.APIVersionForm + "$",
		"apiVersionOrOld":  "^([a-z][a-z0-9-]*/)?[a-z][a-z0-9-]*/[a-z][a-z0-9-]*/" + contracts.VersionForm + "$",
		"headerApiVersion": "^[a-z][a-z0-9-]*(/[a-z][a-z0-9-]*)*/" + contracts.VersionForm + "$",
	} {
		def, _ := defs[name].(map[string]any)
		if got, _ := def["pattern"].(string); got != want {
			t.Errorf("$defs/%s pattern is not the one built from VersionForm:\n got %s\nwant %s", name, got, want)
		}
	}
}

// bareVersionPart finds a contract version's number written by a pattern: v[0-9]+ closed by ), $ or |.
var bareVersionPart = regexp.MustCompile(`v\[0-9\]\+([)$|]|$)`)

// No schema writes a contract version's name by a pattern of its own: a field that holds one points to versionNames by $ref, so the rule is in one place. A release tag such as v1.2.3 is not a version name (V-4) and keeps its own pattern.
func TestVersionNamesAreWrittenOnce(t *testing.T) {
	for _, dir := range versionDirs(t) {
		schemas, _ := filepath.Glob(filepath.Join(dir, "*"+schemaSuffix))
		for _, path := range schemas {
			if filepath.ToSlash(path) == versionNames {
				continue
			}
			for _, p := range patternsIn(readJSON(t, path), nil) {
				if bareVersionPart.MatchString(p) && !strings.Contains(p, `\.[0-9]`) || strings.Contains(p, "(alpha|beta)") {
					t.Errorf("%s: the pattern %s writes a contract version's name; point to %s instead", path, p, versionNames)
				}
			}
		}
	}
}

// A name that was good stays good (CT-RULE-1): the definitions only widen, so each of these old names still meets its definition.
func TestVersionDefinitionsStillTakeTheOldNames(t *testing.T) {
	defs := readJSON(t, versionNames).(map[string]any)["$defs"].(map[string]any)
	for name, olds := range map[string][]string{
		"version":          {"v0", "v1", "v9", "v10", "v123"},
		"apiVersion":       {"naywee/designer/design/v7", "naywee/example/app/v1", "naywee/designer/design/v10"},
		"apiVersionOrOld":  {"app/kanban/v1", "naywee/designer/design/v7", "designer/design/v10"},
		"headerApiVersion": {"a/b/c/d/v1", "designer/design/v7", "naywee/designer/design/v123"},
	} {
		def, _ := defs[name].(map[string]any)
		pattern, _ := def["pattern"].(string)
		re, err := regexp.Compile(pattern)
		if err != nil {
			t.Fatalf("$defs/%s: %v", name, err)
		}
		for _, old := range olds {
			if !re.MatchString(old) {
				t.Errorf("$defs/%s no longer takes %s", name, old)
			}
		}
	}
}

// patternsIn appends every pattern keyword's value in node to found.
func patternsIn(node any, found []string) []string {
	switch n := node.(type) {
	case map[string]any:
		for k, v := range n {
			if s, ok := v.(string); ok && k == "pattern" {
				found = append(found, s)
				continue
			}
			found = patternsIn(v, found)
		}
	case []any:
		for _, v := range n {
			found = patternsIn(v, found)
		}
	}
	return found
}
