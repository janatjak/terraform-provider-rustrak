// SPDX-License-Identifier: MPL-2.0

package uptimemonitor

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Rustrak returns an assertion with its keys in its own order and the
// defaults of a json_path check filled in; both forms are the same.
func TestAssertionSemanticEquality(t *testing.T) {
	t.Parallel()

	configured := `{"root":{"op":"and","children":[` +
		`{"op":"status_code_check","value":200,"operator":{"cmp":"equals"}},` +
		`{"op":"not","operand":{"op":"json_path","value":"$.error"}}]}}`
	stored := `{"root":{"children":[` +
		`{"operator":{"cmp":"equals"},"op":"status_code_check","value":200},` +
		`{"op":"not","operand":{"op":"json_path","value":"$.error","operator":{"cmp":"always"},` +
		`"operand":{"jsonpath_op":"none"}}}],"op":"and"}}`
	other := strings.Replace(configured, "200", "204", 1)

	equal, _ := assertionOf(configured).StringSemanticEquals(context.Background(), assertionOf(stored))
	if !equal {
		t.Error("the stored form must equal the configured one")
	}

	equal, _ = assertionOf(configured).StringSemanticEquals(context.Background(), assertionOf(other))
	if equal {
		t.Error("another status code must not be equal")
	}
}

func TestValidateAssertion(t *testing.T) {
	t.Parallel()

	statusCheck := `{"op":"status_code_check","value":200,"operator":{"cmp":"equals"}}`
	tooMany := `{"root":{"op":"and","children":[` + strings.TrimSuffix(strings.Repeat(statusCheck+",", 16), ",") + `]}}`

	testCases := []struct {
		name      string
		assertion string
		wantError string
	}{
		{
			name:      "status code",
			assertion: `{"root":` + statusCheck + `}`,
		},
		{
			name: "header with a glob",
			assertion: `{"root":{"op":"header_check","key_op":{"cmp":"equals"},` +
				`"key_operand":{"header_op":"literal","value":"content-type"},"value_op":{"cmp":"equals"},` +
				`"value_operand":{"header_op":"glob","pattern":{"value":"application/json*"}}}}`,
		},
		{
			name:      "json path with defaults left out",
			assertion: `{"root":{"op":"json_path","value":"$.status"}}`,
		},
		{
			name:      "fifteen checks under one and",
			assertion: strings.Replace(tooMany, statusCheck+",", "", 1),
		},
		{
			name:      "sixteen checks under one and",
			assertion: tooMany,
			wantError: "more than 16 assertion operations",
		},
		{
			name:      "misspelt operator",
			assertion: `{"root":{"op":"json_path","value":"$.status","operater":{"cmp":"equals"}}}`,
			wantError: `root: unknown key "operater"`,
		},
		{
			name:      "unknown op",
			assertion: `{"root":{"op":"body_check"}}`,
			wantError: "root: unknown op body_check",
		},
		{
			name:      "status code out of range",
			assertion: `{"root":{"op":"status_code_check","value":70000,"operator":{"cmp":"equals"}}}`,
			wantError: "not a number from 0 to 65535",
		},
		{
			name:      "unknown comparison",
			assertion: `{"root":{"op":"status_code_check","value":200,"operator":{"cmp":"matches"}}}`,
			wantError: "cmp must be one of",
		},
		{
			name: "literal that is not a string",
			assertion: `{"root":{"op":"json_path","value":"$.count","operator":{"cmp":"equals"},` +
				`"operand":{"jsonpath_op":"literal","value":3}}}`,
			wantError: `a literal needs "value", a string`,
		},
		{
			name:      "missing root",
			assertion: `{"op":"and","children":[]}`,
			wantError: `unknown key`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := validateAssertion(tc.assertion)

			switch {
			case tc.wantError == "" && err != nil:
				t.Errorf("validateAssertion() = %v, want no error", err)
			case tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)):
				t.Errorf("validateAssertion() = %v, want an error containing %q", err, tc.wantError)
			}
		})
	}
}

// A null assertion is sent as null, so an update removes a stored one;
// left out, Rustrak would keep it.
func TestCheckFromPlanSendsNullAssertion(t *testing.T) {
	t.Parallel()

	check, diags := checkFromPlan(resourceModel{Assertion: assertionNull()})
	if diags.HasError() {
		t.Fatal(diags)
	}

	if !check.Assertion.IsNull() {
		t.Errorf("assertion = %v, want an explicit null", fmt.Sprint(check.Assertion))
	}
}

// State read from Rustrak takes the form jsonencode gives the same
// assertion, so an import shows no change.
func TestCompactAssertionMatchesJSONEncode(t *testing.T) {
	t.Parallel()

	stored := `{"root":{"op":"and","children":[` +
		`{"op":"status_code_check","value":200,"operator":{"cmp":"equals"}},` +
		`{"op":"json_path","value":"$.status","operator":{"cmp":"always"},"operand":{"jsonpath_op":"none"}}]}}`
	// jsonencode({ root = { op = "and", children = [ { op = "status_code_check", … }, { op = "json_path", value = "$.status" } ] } })
	encoded := `{"root":{"children":[{"op":"status_code_check","operator":{"cmp":"equals"},"value":200},` +
		`{"op":"json_path","value":"$.status"}],"op":"and"}}`

	compact, err := compactAssertion(stored)
	if err != nil {
		t.Fatal(err)
	}

	if compact != encoded {
		t.Errorf("compactAssertion() =\n%s\nwant\n%s", compact, encoded)
	}
}

// An assertion unknown at plan time skipped the validator; building the
// request checks it again.
func TestCheckFromPlanRefusesMisspeltAssertion(t *testing.T) {
	t.Parallel()

	_, diags := checkFromPlan(resourceModel{
		Assertion: assertionOf(`{"root":{"op":"json_path","value":"$.status","operater":{"cmp":"equals"}}}`),
	})

	if !diags.HasError() {
		t.Error("a misspelt key must be refused before the request is sent")
	}
}
