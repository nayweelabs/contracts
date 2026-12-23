// Package metadata reads the fields every app's resource keeps in its metadata.
// What a field means is written once, in its schema in metadata/v1/ (CT-RULE-5).
package metadata

import "slices"

// TagsField is the name of the metadata field that holds a resource's tags (metadata/v1/tags.schema.json).
const TagsField = "tags"

// Tags returns the tags in a resource's metadata. It returns nil when the field is missing, empty or not a list, and skips any item that is not a string.
func Tags(meta map[string]any) []string {
	var items []any
	switch field := meta[TagsField].(type) {
	case []string:
		if len(field) == 0 {
			return nil
		}
		return slices.Clone(field)
	case []any:
		items = field
	default:
		return nil
	}
	var tags []string
	for _, item := range items {
		if tag, ok := item.(string); ok {
			tags = append(tags, tag)
		}
	}
	return tags
}
