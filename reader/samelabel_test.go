package reader_test

import (
	"encoding/json"
	"os"
	"testing"

	"go.naywee.com/contracts/v2/reader"
)

// SameLabel says what Designer's SameLabel says of each pair in its parity cases, copied to testdata/same-label.json.
func TestSameLabelHoldsTheParityPairs(t *testing.T) {
	raw, err := os.ReadFile("testdata/same-label.json")
	if err != nil {
		t.Fatal(err)
	}
	var parity struct {
		Pairs [][3]any `json:"pairs"`
	}
	if err := json.Unmarshal(raw, &parity); err != nil || len(parity.Pairs) == 0 {
		t.Fatalf("testdata/same-label.json: %v", err)
	}
	for _, p := range parity.Pairs {
		a, b, same := p[0].(string), p[1].(string), p[2].(bool)
		if got := reader.SameLabel(a, b); got != same {
			t.Errorf("SameLabel(%q, %q) = %v, want %v", a, b, got, same)
		}
	}
}

// LabelKey writes each code point as its simple lower case, final sigma as sigma and İ as i.
func TestLabelKey(t *testing.T) {
	for in, want := range map[string]string{"Reads": "reads", "ΚΑΛΕΣ": "καλεσ", "İzler": "izler", "STRAẞE": "straße", "ı": "ı"} {
		if got := reader.LabelKey(in); got != want {
			t.Errorf("LabelKey(%q) = %q, want %q", in, got, want)
		}
	}
}
