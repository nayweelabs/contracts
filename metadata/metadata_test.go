package metadata_test

import (
	"slices"
	"testing"

	"go.naywee.com/contracts/v2/metadata"
)

func TestTags(t *testing.T) {
	cases := []struct {
		name string
		meta map[string]any
		want []string
	}{
		{"no metadata", nil, nil},
		{"no field", map[string]any{"name": "billing"}, nil},
		{"some, as decoded", map[string]any{metadata.TagsField: []any{"billing", "draft"}}, []string{"billing", "draft"}},
		{"some, as built in Go", map[string]any{metadata.TagsField: []string{"billing"}}, []string{"billing"}},
		{"empty list", map[string]any{metadata.TagsField: []any{}}, nil},
		{"empty list built in Go", map[string]any{metadata.TagsField: []string{}}, nil},
		{"not a list", map[string]any{metadata.TagsField: "billing"}, nil},
		{"items that are not strings are skipped", map[string]any{metadata.TagsField: []any{"billing", 3, nil, map[string]any{}}}, []string{"billing"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := metadata.Tags(c.meta); !slices.Equal(got, c.want) {
				t.Errorf("Tags(%v) = %q, want %q", c.meta, got, c.want)
			}
		})
	}
}
