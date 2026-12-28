// SPDX-License-Identifier: MPL-2.0

package project

import (
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestPIIConfigValidator(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		config   types.String
		errors   []string
		warnings []string
	}{
		"null":     {config: types.StringNull()},
		"unknown":  {config: types.StringUnknown()},
		"empty":    {config: types.StringValue(`{}`)},
		"not JSON": {config: types.StringValue(`{`)},
		"built-in and own rules": {
			config: types.StringValue(`{"rules":{"order":{"type":"pattern","pattern":"ORD"}},"applications":{"$string":["order","@email:mask"]}}`),
		},
		"copied from Sentry": {
			config: types.StringValue(`{"rules":{},"vars":{"hashKey":null},"applications":{}}`),
		},
		"misspelled keys": {
			config: types.StringValue(`{"rule":{},"application":{"$string":["@email"]}}`),
			errors: []string{`"application"`, `"rule"`},
		},
		"key in another case": {
			config: types.StringValue(`{"Applications":{"$string":["@email"]}}`),
			errors: []string{`"Applications"`},
		},
		"undefined rule, reported once": {
			config:   types.StringValue(`{"rules":{"order":{"type":"email"}},"applications":{"$string":["ordr"],"$message":["ordr"]}}`),
			warnings: []string{`"ordr"`},
		},
		"undefined rules inside other rules": {
			config: types.StringValue(`{"rules":{"all":{"type":"multiple","rules":["@ip","one"]},"other":{"type":"alias","rule":"two"}},` +
				`"applications":{"$string":["all","other"]}}`),
			warnings: []string{`"one"`, `"two"`},
		},
		"another shape, which Rustrak refuses": {
			config: types.StringValue(`{"applications":["order"]}`),
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			req := validator.StringRequest{Path: path.Root("relay_pii_config"), ConfigValue: tc.config}
			resp := &validator.StringResponse{}
			piiConfigValidator{}.ValidateString(t.Context(), req, resp)

			expectDetails(t, "errors", resp.Diagnostics.Errors(), tc.errors)
			expectDetails(t, "warnings", resp.Diagnostics.Warnings(), tc.warnings)
		})
	}
}

// expectDetails checks that got has one diagnostic for each of want, in
// order, with that text in its detail.
func expectDetails(t *testing.T, kind string, got diag.Diagnostics, want []string) {
	t.Helper()

	matches := slices.EqualFunc(got, want, func(diagnostic diag.Diagnostic, text string) bool {
		return strings.Contains(diagnostic.Detail(), text)
	})
	if !matches {
		t.Errorf("%s = %v, want details with %v", kind, got, want)
	}
}
