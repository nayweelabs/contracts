package reader

import (
	"strings"
	"unicode"
)

// foldTable is each code point LabelKey writes as another instead of lowering it: final sigma is sigma, so "ΚΑΛΕΣ" is "καλες"; İ is i, as unicode.ToLower gives it, written here because JavaScript lowers it to two code points.
var foldTable = map[rune]rune{'ς': 'σ', 'İ': 'i'}

// LabelKey is the form two labels are compared in: a design's words match without regard to case, so "Reads" on a Link is the line word "reads". It folds one code point at a time, each to its simple lower case, so it never looks at the letters around one; ß stays ß, never ss.
// It is Designer's LabelKey (e-designer src/cli/internal/definitions/samelabel.go), moved here so the reader takes plain values and never a fold from product code; its parity cases are testdata/same-label.json, copied from Designer's test/parity/same-label.json.
func LabelKey(label string) string {
	return strings.Map(func(r rune) rune {
		if f, ok := foldTable[r]; ok {
			return f
		}
		return unicode.ToLower(r)
	}, label)
}

// SameLabel is whether a and b are one label, as LabelKey compares them.
func SameLabel(a, b string) bool { return LabelKey(a) == LabelKey(b) }
