// SPDX-License-Identifier: MPL-2.0

package project

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func stringSet(values ...string) types.Set {
	elements := make([]attr.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, types.StringValue(value))
	}

	return types.SetValueMust(types.StringType, elements)
}

// Rustrak takes the data scrubbing settings only on update, so each one that
// differs from what a new project has needs the follow-up request.
func TestAddScrubbing(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		settings func(*resourceModel)
		changed  bool
		want     string
	}{
		"defaults": {
			want: `{"relay_pii_config":"","safe_fields":[],"scrub_data":true,"scrub_defaults":true,"sensitive_fields":[]}`,
		},
		"scrubber off": {
			settings: func(p *resourceModel) { p.ScrubData = types.BoolValue(false) },
			changed:  true,
			want:     `{"relay_pii_config":"","safe_fields":[],"scrub_data":false,"scrub_defaults":true,"sensitive_fields":[]}`,
		},
		"default scrubbers off": {
			settings: func(p *resourceModel) { p.ScrubDefaults = types.BoolValue(false) },
			changed:  true,
			want:     `{"relay_pii_config":"","safe_fields":[],"scrub_data":true,"scrub_defaults":false,"sensitive_fields":[]}`,
		},
		"sensitive fields": {
			settings: func(p *resourceModel) { p.SensitiveFields = stringSet("pin") },
			changed:  true,
			want:     `{"relay_pii_config":"","safe_fields":[],"scrub_data":true,"scrub_defaults":true,"sensitive_fields":["pin"]}`,
		},
		"safe fields": {
			settings: func(p *resourceModel) { p.SafeFields = stringSet("extra.order.**") },
			changed:  true,
			want:     `{"relay_pii_config":"","safe_fields":["extra.order.**"],"scrub_data":true,"scrub_defaults":true,"sensitive_fields":[]}`,
		},
		"rules": {
			settings: func(p *resourceModel) { p.RelayPIIConfig = jsontypes.NewNormalizedValue(`{}`) },
			changed:  true,
			want:     `{"relay_pii_config":"{}","safe_fields":[],"scrub_data":true,"scrub_defaults":true,"sensitive_fields":[]}`,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var body rustrakapi.UpdateProject

			changed, diags := addScrubbing(context.Background(), &body, planWith(tc.settings).projectAttributes)
			if diags.HasError() {
				t.Fatal(diags)
			}

			if changed != tc.changed {
				t.Errorf("changed = %v, want %v", changed, tc.changed)
			}

			if got := toJSON(t, body); got != tc.want {
				t.Errorf("body =\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

func TestReadScrubbing(t *testing.T) {
	t.Parallel()

	var got projectAttributes

	diags := got.readScrubbing(context.Background(), &rustrakapi.ProjectResponse{
		ScrubData:       true,
		SensitiveFields: []string{"pin", "iban", "pin"},
		RelayPiiConfig:  nullable.NewNullableWithValue(`{ "rules": {}, "applications": {"$string": ["@ip", "@email"]} }`),
	})
	if diags.HasError() {
		t.Fatal(diags)
	}

	if want := stringSet("iban", "pin"); !got.SensitiveFields.Equal(want) {
		t.Errorf("sensitive fields = %s, want %s", got.SensitiveFields, want)
	}

	if want := stringSet(); !got.SafeFields.Equal(want) {
		t.Errorf("safe fields = %s, want %s", got.SafeFields, want)
	}

	if want := `{"applications":{"$string":["@ip","@email"]},"rules":{}}`; got.RelayPIIConfig.ValueString() != want {
		t.Errorf("rules = %s, want %s", got.RelayPIIConfig.ValueString(), want)
	}
}
