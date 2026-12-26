package reader_test

import (
	"strings"
	"testing"

	"go.naywee.com/contracts/v2/reader"
)

// The design-file step refuses what Designer's check refuses, a label both annotates and traverses, and any file not on design/v5.
func TestUpgradeDesignFileV6Refuses(t *testing.T) {
	both := map[string]bool{"calls": true}
	step := reader.UpgradeDesignFileV6(strings.ToLower, both, both)
	link := `{"apiVersion": "naywee/designer/design/%s", "kind": "Link", "metadata": {"id": "0b9d8c7e6f5a4b3c2d1e0f9a8b7c6d5e", "name": "calls"}, "spec": {"from": "3f1c0a9e2b7d4c6a8e5f1b2d3c4a5e6f", "to": "7a2e9c1b4d6f8a0c2e4b6d8f0a1c3e5b", "label": "calls"}}`
	for _, c := range []struct{ form, says string }{
		{"v5", "both features.edges annotates and traverses"},
		{"v6", "not a design/v5 file"},
	} {
		_, err := step([]byte(strings.Replace(link, "%s", c.form, 1)))
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("a %s Link: got %v, want an error saying %q", c.form, err, c.says)
		}
	}
}
