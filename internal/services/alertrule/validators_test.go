// SPDX-License-Identifier: MPL-2.0

package alertrule

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// A resolution never passes min_level, so a rule with the resolved trigger
// and min_level gets a warning; other rules do not.
func TestLevelIgnoresResolutions(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		alertTypes []string
		minLevel   types.String
		warns      bool
	}{
		"resolved with min_level":       {alertTypes: []string{"new_issue", "resolved"}, minLevel: types.StringValue("error"), warns: true},
		"resolved without min_level":    {alertTypes: []string{"resolved"}, minLevel: types.StringNull()},
		"other triggers with min_level": {alertTypes: []string{"new_issue"}, minLevel: types.StringValue("error")},
		// The level may come from a variable or a resource known only at apply.
		"resolved with unknown min_level": {alertTypes: []string{"resolved"}, minLevel: types.StringUnknown()},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			req := validator.StringRequest{
				Path:        path.Root("min_level"),
				ConfigValue: tc.minLevel,
				Config:      ruleConfig(tc.alertTypes, tc.minLevel),
			}

			var resp validator.StringResponse

			levelIgnoresResolutions{}.ValidateString(context.Background(), req, &resp)

			if warns := resp.Diagnostics.WarningsCount() > 0; warns != tc.warns || resp.Diagnostics.HasError() {
				t.Errorf("diagnostics = %v, want a warning: %t", resp.Diagnostics, tc.warns)
			}
		})
	}
}

// ruleConfig is a configuration holding only alert_types and min_level.
func ruleConfig(alertTypes []string, minLevel types.String) tfsdk.Config {
	elements := make([]tftypes.Value, 0, len(alertTypes))
	for _, alertType := range alertTypes {
		elements = append(elements, tftypes.NewValue(tftypes.String, alertType))
	}

	objectType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"alert_types": tftypes.Set{ElementType: tftypes.String},
		"min_level":   tftypes.String,
	}}

	return tfsdk.Config{
		Schema: schema.Schema{Attributes: map[string]schema.Attribute{
			"alert_types": schema.SetAttribute{ElementType: types.StringType, Required: true},
			"min_level":   schema.StringAttribute{Optional: true},
		}},
		Raw: tftypes.NewValue(objectType, map[string]tftypes.Value{
			"alert_types": tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, elements),
			"min_level":   stringValue(minLevel),
		}),
	}
}

// stringValue converts a framework string to its protocol value.
func stringValue(value types.String) tftypes.Value {
	if value.IsUnknown() {
		return tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	}

	return tftypes.NewValue(tftypes.String, value.ValueStringPointer())
}
