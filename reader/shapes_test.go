package reader_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"go.naywee.com/contracts/v2/reader"
)

const shapesSchema = "https://example.test/reader/shapes/v1/shapes.schema.json"

// Each way a schema reads a present value: the one oneOf branch it meets, every anyOf branch it meets, if's then or else, a key's properties, patternProperties or additionalProperties schema, and a list entry's prefixItems or items schema.
func TestFillReadsEachShape(t *testing.T) {
	s := testSchema(t, "shapes", shapesSchema)
	for _, c := range []struct{ name, thing, want string }{
		{"oneOf, one branch met", `{"pick":{"kind":"a"}}`, `{"pick":{"kind":"a","x":"A"}}`},
		{"oneOf, the other branch met", `{"pick":{"kind":"c"}}`, `{"pick":{"kind":"c","y":"C"}}`},
		{"oneOf, two branches met: nothing filled", `{"pick":{"kind":"b"}}`, `{"pick":{"kind":"b"}}`},
		{"oneOf, no branch met: nothing filled", `{"pick":{"kind":"z"}}`, `{"pick":{"kind":"z"}}`},
		{"anyOf, both branches met", `{"any":{"a":0,"b":0}}`, `{"any":{"a":0,"b":0,"p":1,"q":2}}`},
		{"anyOf, one branch met", `{"any":{"a":0}}`, `{"any":{"a":0,"p":1}}`},
		{"if, then", `{"cond":{"on":true}}`, `{"cond":{"on":true,"t":"then"}}`},
		{"if, else", `{"cond":{}}`, `{"cond":{"e":"else"}}`},
		{"a key by properties, by pattern and by additionalProperties", `{"keys":{"fixed":{},"p-1":{},"z":{}}}`, `{"keys":{"fixed":{"f":"F"},"p-1":{"a":"P"},"z":{"b":"ADD"}}}`},
		{"a list entry by prefixItems, then by items", `{"pair":[{},{}]}`, `{"pair":[{"first":true},{"rest":true}]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.Fill([]byte(c.thing), nil, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			sameJSON(t, got, `{"count":3,"nested":{"n":5,"deep":{"m":1,"k":"K"}},`+strings.TrimPrefix(c.want, "{"))
		})
	}
}

// A default object comes with the defaults inside it, and a default inside a present object is filled; a rule reads a fixed default filled in the same object, though its name sorts first.
func TestFillNestedDefaultsAndRuleAfterDefault(t *testing.T) {
	s := testSchema(t, "shapes", shapesSchema)
	got, err := s.Fill([]byte(`{"nested":{"deep":{}},"early":{}}`), nil, findingR1)
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, `{"count":3,"nested":{"n":5,"deep":{"k":"K"}},"early":{"kind":"about","to":"r1"}}`)
}

// Full gives a default object with its own defaults filled, so Full of the thing with what Full gave written gives nothing (G-CODE-9 bullet 3).
func TestFullIsWholeAtOnce(t *testing.T) {
	s := testSchema(t, "shapes", shapesSchema)
	add, err := s.Full([]byte(`{}`), reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	want := []reader.Field{
		{Pointer: "/count", Value: json.Number("3")},
		{Pointer: "/nested", Value: map[string]any{"n": json.Number("5"), "deep": map[string]any{"m": json.Number("1"), "k": "K"}}},
	}
	if !reflect.DeepEqual(add, want) {
		t.Fatalf("got %#v\nwant %#v", add, want)
	}
	written := map[string]any{}
	for _, f := range add {
		written[strings.TrimPrefix(f.Pointer, "/")] = f.Value
	}
	text, _ := json.Marshal(written)
	again, err := s.Full(text, reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Errorf("Full of a thing with its fields written gave %v", again)
	}
}

// A value given by a default is a copy: changing what one call gave never changes what the next gives.
func TestDefaultNotShared(t *testing.T) {
	s := testSchema(t, "shapes", shapesSchema)
	first, err := s.Full([]byte(`{}`), reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	nested := first[1].Value.(map[string]any)
	nested["n"] = "changed"
	nested["deep"].(map[string]any)["m"] = "changed"
	second, err := s.Full([]byte(`{}`), reader.Around{})
	if err != nil {
		t.Fatal(err)
	}
	if got := second[1].Value.(map[string]any); got["n"] != json.Number("5") || got["deep"].(map[string]any)["m"] != json.Number("1") {
		t.Errorf("the second call gave %v", got)
	}
}

// A missing x-missing: none field reads as none, so setting it to none writes nothing; numbers compare by value; a malformed pointer is an error.
func TestChangesNoneNumbersAndPointers(t *testing.T) {
	s := testSchema(t, "shapes", shapesSchema)
	for _, c := range []struct {
		name, pointer string
		value         any
		want          bool
	}{
		{"a missing none list set to empty", "/tags", []string{}, false},
		{"a missing none map set to empty", "/meta", map[string]any{}, false},
		{"a missing none field taken out", "/tags", nil, false},
		{"a missing none list set to a value", "/tags", []string{"x"}, true},
		{"3.0 set to the default 3", "/count", 3.0, false},
		{"3 written as 3.0, set to 3", "/count", json.Number("3.0"), false},
		{"a default set to another number", "/count", 4, true},
		{"a missing field with a default taken out", "/count", nil, false},
		{"a none field inside a default object set to empty", "/nested/list", []string{}, false},
		{"a none field inside a default object set to a value", "/nested/list", []string{"x"}, true},
		{"a field inside a missing object taken out", "/pick/x", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.Changes([]byte(`{}`), nil, c.pointer, c.value, reader.Around{})
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
	written, err := s.Changes([]byte(`{"count":3.0}`), nil, "/count", 3, reader.Around{})
	if err != nil || written {
		t.Errorf("a written 3.0 set to 3 got %v, %v; want no change", written, err)
	}
	for _, c := range []struct {
		name, thing, pointer string
		want                 bool
	}{
		{"a written field equal to its default taken out", `{"count":3}`, "/count", false},
		{"a written field other than its default taken out", `{"count":4}`, "/count", true},
		{"a written none list that is empty taken out", `{"tags":[]}`, "/tags", false},
		{"a written none list with a value taken out", `{"tags":["x"]}`, "/tags", true},
	} {
		got, err := s.Changes([]byte(c.thing), nil, c.pointer, nil, reader.Around{})
		if err != nil || got != c.want {
			t.Errorf("%s: got %v, %v; want %v", c.name, got, err, c.want)
		}
	}
	if _, err := s.Changes([]byte(`{}`), nil, "count", 3, reader.Around{}); err == nil {
		t.Error("a pointer with no leading / was taken")
	}
}

// Same reads a none field written as none and a missing one as one, and any other difference as a difference.
func TestSame(t *testing.T) {
	s := testSchema(t, "shapes", shapesSchema)
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{`{}`, `{"tags":[],"meta":{},"count":3.0}`, true},
		{`{}`, `{"nested":{"list":[]}}`, true},
		{`{}`, `{"tags":["x"]}`, false},
		{`{}`, `{"count":4}`, false},
	} {
		got, err := s.Same([]byte(c.a), []byte(c.b), reader.Around{})
		if err != nil || got != c.want {
			t.Errorf("Same(%s, %s) got %v, %v; want %v", c.a, c.b, got, err, c.want)
		}
	}
}

// Empty input, and anything after the one JSON value, is refused, saying what was read.
func TestReadRefusesBadInput(t *testing.T) {
	s := testSchema(t, "shapes", shapesSchema)
	for _, thing := range []string{``, `{} trailing`, `{} {}`} {
		if _, err := s.Fill([]byte(thing), nil, reader.Around{}); err == nil || !strings.Contains(err.Error(), "read thing") {
			t.Errorf("Fill of %q got %v, want a read thing error", thing, err)
		}
		if _, err := s.Full([]byte(thing), reader.Around{}); err == nil || !strings.Contains(err.Error(), "read thing") {
			t.Errorf("Full of %q got %v, want a read thing error", thing, err)
		}
	}
}
