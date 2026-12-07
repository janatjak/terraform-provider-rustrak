// SPDX-License-Identifier: MPL-2.0

package uptimemonitor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// maxAssertionNodes is how many operations an assertion may hold, and/or/not
// included (models/uptime_assertion.rs).
const maxAssertionNodes = 16

var (
	_ basetypes.StringTypable                    = assertionType{}
	_ basetypes.StringValuableWithSemanticEquals = assertionValue{}
)

// assertionType is the type of the assertion attribute: JSON in Sentry's
// uptime assertion format. Rustrak stores the tree as it parses it, so it
// comes back with its keys in another order and with the defaults of a
// json_path check filled in; assertionValue compares the two forms by what
// they mean.
type assertionType struct {
	basetypes.StringType
}

func (t assertionType) Equal(o attr.Type) bool {
	_, ok := o.(assertionType)

	return ok
}

func (t assertionType) String() string {
	return "uptimemonitor.assertionType"
}

func (t assertionType) ValueFromString(_ context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return assertionValue{StringValue: in}, nil
}

func (t assertionType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	value, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}

	stringValue, ok := value.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", value)
	}

	return assertionValue{StringValue: stringValue}, nil
}

func (t assertionType) ValueType(context.Context) attr.Value {
	return assertionValue{}
}

// assertionValue is an assertion as JSON text.
type assertionValue struct {
	basetypes.StringValue
}

func assertionNull() assertionValue {
	return assertionValue{StringValue: basetypes.NewStringNull()}
}

func assertionOf(text string) assertionValue {
	return assertionValue{StringValue: basetypes.NewStringValue(text)}
}

func (v assertionValue) Equal(o attr.Value) bool {
	other, ok := o.(assertionValue)

	return ok && v.StringValue.Equal(other.StringValue)
}

func (v assertionValue) Type(context.Context) attr.Type {
	return assertionType{}
}

// StringSemanticEquals reports whether two assertions are the same once
// Rustrak has stored them.
func (v assertionValue) StringSemanticEquals(_ context.Context, other basetypes.StringValuable) (bool, diag.Diagnostics) {
	otherValue, ok := other.(assertionValue)
	if !ok {
		return false, nil
	}

	// Text that does not parse is not the same as anything else: the
	// framework then compares it byte by byte.
	current, currentErr := canonicalAssertion(v.ValueString())
	proposed, proposedErr := canonicalAssertion(otherValue.ValueString())

	return currentErr == nil && proposedErr == nil && current == proposed, nil
}

// compactAssertion is an assertion in the form jsonencode gives it: keys
// sorted, no spaces, and a json_path check without the operator and operand
// Rustrak fills in when they are left out. State takes this form when it
// comes from Rustrak, so importing a monitor configured with jsonencode shows
// no change.
func compactAssertion(text string) (string, error) {
	var assertion map[string]any
	if err := json.Unmarshal([]byte(text), &assertion); err != nil {
		return "", err
	}

	if root, ok := assertion["root"].(map[string]any); ok {
		walkOperations(root, removeDefaults)
	}

	compact, err := json.Marshal(assertion)

	return string(compact), err
}

// canonicalAssertion is an assertion the way Rustrak returns it: keys sorted
// and every json_path check with its operator and operand.
func canonicalAssertion(text string) (string, error) {
	var assertion map[string]any
	if err := json.Unmarshal([]byte(text), &assertion); err != nil {
		return "", err
	}

	if root, ok := assertion["root"].(map[string]any); ok {
		walkOperations(root, fillDefaults)
	}

	canonical, err := json.Marshal(assertion)

	return string(canonical), err
}

// walkOperations calls visit on an operation and on every operation under it.
func walkOperations(node map[string]any, visit func(map[string]any)) {
	visit(node)

	switch node["op"] {
	case "and", "or":
		children, _ := node["children"].([]any)
		for _, child := range children {
			if childNode, ok := child.(map[string]any); ok {
				walkOperations(childNode, visit)
			}
		}

	case "not":
		if operand, ok := node["operand"].(map[string]any); ok {
			walkOperations(operand, visit)
		}
	}
}

// The values Rustrak gives a json_path check's operator and operand when they
// are left out.
var (
	defaultOperator = map[string]any{"cmp": "always"}
	defaultOperand  = map[string]any{"jsonpath_op": "none"}
)

func removeDefaults(node map[string]any) {
	if node["op"] != "json_path" {
		return
	}

	if reflect.DeepEqual(node["operator"], defaultOperator) {
		delete(node, "operator")
	}

	if reflect.DeepEqual(node["operand"], defaultOperand) {
		delete(node, "operand")
	}
}

// fillDefaults adds what Rustrak adds to a json_path check.
func fillDefaults(node map[string]any) {
	if node["op"] != "json_path" {
		return
	}

	if _, ok := node["operator"]; !ok {
		node["operator"] = defaultOperator
	}

	if _, ok := node["operand"]; !ok {
		node["operand"] = defaultOperand
	}
}

// assertionValidator checks an assertion's shape at plan time. Rustrak
// ignores keys it does not know, so a misspelt "operator" would silently turn
// a check into one that always passes; this refuses unknown keys instead.
// The JSONPath and glob grammars are left to Rustrak, whose error names the
// operation.
type assertionValidator struct{}

func (assertionValidator) Description(context.Context) string {
	return "must be an uptime assertion in Sentry's format"
}

func (v assertionValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (assertionValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if err := validateAssertion(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid uptime assertion", err.Error())
	}
}

func validateAssertion(text string) error {
	decoder := json.NewDecoder(bytes.NewReader([]byte(text)))
	decoder.UseNumber()

	var assertion map[string]any
	if err := decoder.Decode(&assertion); err != nil {
		return fmt.Errorf("not a JSON object: %w", err)
	}

	if err := onlyKeys(assertion, "root"); err != nil {
		return err
	}

	root, ok := assertion["root"].(map[string]any)
	if !ok {
		return errors.New(`needs a "root" operation`)
	}

	nodes := 0

	return validateOperation(root, "root", &nodes)
}

func validateOperation(node map[string]any, at string, nodes *int) error {
	*nodes++
	if *nodes > maxAssertionNodes {
		return fmt.Errorf("more than %d assertion operations", maxAssertionNodes)
	}

	switch op := node["op"]; op {
	case "and", "or":
		return validateChildren(node, at, nodes)

	case "not":
		return validateNot(node, at, nodes)

	case "status_code_check":
		return validateStatusCode(node, at)

	case "json_path":
		return validateJSONPath(node, at)

	case "header_check":
		return validateHeader(node, at)

	default:
		return fmt.Errorf("%s: unknown op %v; use and, or, not, status_code_check, json_path or header_check", at, op)
	}
}

func validateChildren(node map[string]any, at string, nodes *int) error {
	if err := onlyKeysAt(node, at, "op", "children"); err != nil {
		return err
	}

	children, ok := node["children"].([]any)
	if !ok {
		return fmt.Errorf(`%s: needs "children", a list of operations`, at)
	}

	for i, child := range children {
		childAt := fmt.Sprintf("%s.children[%d]", at, i)

		childNode, ok := child.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: must be an operation", childAt)
		}

		if err := validateOperation(childNode, childAt, nodes); err != nil {
			return err
		}
	}

	return nil
}

func validateNot(node map[string]any, at string, nodes *int) error {
	if err := onlyKeysAt(node, at, "op", "operand"); err != nil {
		return err
	}

	operand, ok := node["operand"].(map[string]any)
	if !ok {
		return fmt.Errorf(`%s: needs "operand", an operation`, at)
	}

	return validateOperation(operand, at+".operand", nodes)
}

func validateStatusCode(node map[string]any, at string) error {
	if err := onlyKeysAt(node, at, "op", "value", "operator"); err != nil {
		return err
	}

	code, ok := node["value"].(json.Number)
	if !ok {
		return fmt.Errorf(`%s: needs "value", a status code`, at)
	}

	if value, err := code.Int64(); err != nil || value < 0 || value > math.MaxUint16 {
		return fmt.Errorf("%s: status code %s is not a number from 0 to 65535", at, code)
	}

	return validateComparison(node, "operator", at, true)
}

func validateJSONPath(node map[string]any, at string) error {
	if err := onlyKeysAt(node, at, "op", "value", "operator", "operand"); err != nil {
		return err
	}

	if path, ok := node["value"].(string); !ok || path == "" {
		return fmt.Errorf(`%s: needs "value", a JSONPath such as "$.status"`, at)
	}

	if err := validateComparison(node, "operator", at, false); err != nil {
		return err
	}

	return validateOperand(node, "operand", "jsonpath_op", at, false)
}

func validateHeader(node map[string]any, at string) error {
	if err := onlyKeysAt(node, at, "op", "key_op", "key_operand", "value_op", "value_operand"); err != nil {
		return err
	}

	for _, key := range []string{"key_op", "value_op"} {
		if err := validateComparison(node, key, at, true); err != nil {
			return err
		}
	}

	for _, key := range []string{"key_operand", "value_operand"} {
		if err := validateOperand(node, key, "header_op", at, true); err != nil {
			return err
		}
	}

	return nil
}

var comparisons = []string{"always", "never", "less_than", "greater_than", "equals", "not_equal"}

func validateComparison(node map[string]any, key, at string, required bool) error {
	value, present := node[key]
	if !present {
		if required {
			return fmt.Errorf(`%s: needs %q, such as {"cmp": "equals"}`, at, key)
		}

		return nil
	}

	comparison, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf(`%s.%s: must be an object such as {"cmp": "equals"}`, at, key)
	}

	if err := onlyKeysAt(comparison, at+"."+key, "cmp"); err != nil {
		return err
	}

	if cmp, _ := comparison["cmp"].(string); !slices.Contains(comparisons, cmp) {
		return fmt.Errorf("%s.%s: cmp must be one of %v", at, key, comparisons)
	}

	return nil
}

// validateOperand checks a JSONPath or header operand: none, a literal
// string or a glob pattern, told apart by tag.
func validateOperand(node map[string]any, key, tag, at string, required bool) error {
	value, present := node[key]
	if !present {
		if required {
			return fmt.Errorf(`%s: needs %q, such as {%q: "literal", "value": "…"}`, at, key, tag)
		}

		return nil
	}

	operand, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("%s.%s: must be an object", at, key)
	}

	operandAt := at + "." + key

	switch operand[tag] {
	case "none":
		return onlyKeysAt(operand, operandAt, tag)

	case "literal":
		if _, ok := operand["value"].(string); !ok {
			return fmt.Errorf(`%s: a literal needs "value", a string`, operandAt)
		}

		return onlyKeysAt(operand, operandAt, tag, "value")

	case "glob":
		pattern, ok := operand["pattern"].(map[string]any)
		if _, isString := pattern["value"].(string); !ok || !isString {
			return fmt.Errorf(`%s: a glob needs "pattern", such as {"value": "ok*"}`, operandAt)
		}

		if err := onlyKeysAt(pattern, operandAt+".pattern", "value"); err != nil {
			return err
		}

		return onlyKeysAt(operand, operandAt, tag, "pattern")

	default:
		return fmt.Errorf("%s: %s must be none, literal or glob", operandAt, tag)
	}
}

func onlyKeys(object map[string]any, allowed ...string) error {
	return onlyKeysAt(object, "the assertion", allowed...)
}

func onlyKeysAt(object map[string]any, at string, allowed ...string) error {
	for key := range object {
		if !slices.Contains(allowed, key) {
			return fmt.Errorf("%s: unknown key %q; it takes %v", at, key, allowed)
		}
	}

	return nil
}
