package contracts

import (
	"bytes"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Loader lets the tests compile and look up schemas the way Validate does.
var Loader = loader

// DecodeAsWritten is how every upgrade step reads its file, so the tests can hold it to json.Unmarshal.
var DecodeAsWritten = decodeAsWritten

// ValidateInline checks doc against an inline schema the way Validate does, for shapes no released schema has, such as unevaluatedItems or two unevaluated levels.
func ValidateInline(schema string, doc []byte) error {
	value, err := jsonschema.UnmarshalJSON(strings.NewReader(schema))
	if err != nil {
		return err
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	if err := c.AddResource("inline.schema.json", value); err != nil {
		return err
	}
	s, err := c.Compile("inline.schema.json")
	if err != nil {
		return err
	}
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		return err
	}
	return invalidOf(s.Validate(parsed), func(string) any { return value })
}

// ProblemListsIn lets the tests ask where a designer/app/v5 answer keeps problems with a level.
var ProblemListsIn = problemListsIn

// Point lets the tests find the schema a JSON pointer names in a schema file.
var Point = point

// RuleV3Codes is UpgradeRuleKitRuleV3's own code list, so a test holds every code to a refused sample.
var RuleV3Codes = ruleV3Codes

// DesignerRuleV9Codes is DesignerRulesV9's own code list, so a test holds every code to a refused sample.
var DesignerRuleV9Codes = designerRuleV9Codes
