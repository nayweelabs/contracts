package contracts_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"go.naywee.com/contracts/v2"
)

const documentPart = "designer/v3/defs.schema.json#/$defs/document"

func TestValidateTakesAPartOfASchema(t *testing.T) {
	doc := []byte(`{"apiVersion":"naywee/designer/design/v3","kind":"Note","metadata":{"id":"0123456789abcdef0123456789abcdef","name":"a-note","title":"A note"}}`)
	if err := contracts.Validate(documentPart, doc); err != nil {
		t.Fatalf("a good document was refused: %v", err)
	}
}

func TestValidateListsEachFailureWithItsLocation(t *testing.T) {
	doc := []byte(`{"apiVersion":"naywee/designer/design/v3","kind":"Note","metadata":{"id":"","tags":["ok",7]},"colour":"blue"}`)
	err := contracts.Validate(documentPart, doc)
	var invalid *contracts.Invalid
	if !errors.As(err, &invalid) {
		t.Fatalf("got %v, want an *Invalid", err)
	}
	at := map[string]bool{}
	for _, f := range invalid.Failures {
		if f.Message == "" {
			t.Errorf("a failure at %q has no message", f.Location)
		}
		at[f.Location] = true
	}
	for _, want := range []string{"", "/metadata/id", "/metadata/tags/1"} {
		if !at[want] {
			t.Errorf("no failure at %q in %+v", want, invalid.Failures)
		}
	}
}

func TestValidateKeepsTheValidatorsOwnError(t *testing.T) {
	err := contracts.Validate(documentPart, []byte(`{}`))
	var cause *jsonschema.ValidationError
	if !errors.As(err, &cause) {
		t.Fatalf("got %v, want the validator's own error inside", err)
	}
	if err.Error() != cause.Error() {
		t.Errorf("the text changed: %q, want %q", err.Error(), cause.Error())
	}
}

func TestValidateNamesAFragmentThatNamesNothing(t *testing.T) {
	err := contracts.Validate("designer/v3/defs.schema.json#/$defs/nothing", []byte(`{}`))
	var invalid *contracts.Invalid
	if err == nil || errors.As(err, &invalid) || !strings.Contains(err.Error(), "/$defs/nothing") {
		t.Fatalf("got %v, want an error naming the fragment", err)
	}
}
