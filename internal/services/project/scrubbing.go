// SPDX-License-Identifier: MPL-2.0

package project

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// addScrubbing adds the data scrubbing settings to body and reports whether
// any differs from what a new project has: both scrubbers on, no fields and
// no rules. Rustrak reads a null in any of them as "unchanged", so an empty
// list and an empty string are what clears them.
func addScrubbing(ctx context.Context, body *rustrakapi.UpdateProject, plan projectAttributes) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics

	sensitiveFields, safeFields := []string{}, []string{}
	diags.Append(common.ElementsAs(ctx, plan.SensitiveFields, &sensitiveFields)...)
	diags.Append(common.ElementsAs(ctx, plan.SafeFields, &safeFields)...)

	body.ScrubData = nullable.NewNullableWithValue(plan.ScrubData.ValueBool())
	body.ScrubDefaults = nullable.NewNullableWithValue(plan.ScrubDefaults.ValueBool())
	body.SensitiveFields = nullable.NewNullableWithValue(sensitiveFields)
	body.SafeFields = nullable.NewNullableWithValue(safeFields)
	body.RelayPiiConfig = nullable.NewNullableWithValue(plan.RelayPIIConfig.ValueString())

	changed := !plan.ScrubData.ValueBool() ||
		!plan.ScrubDefaults.ValueBool() ||
		len(sensitiveFields) > 0 ||
		len(safeFields) > 0 ||
		!plan.RelayPIIConfig.IsNull()

	return changed, diags
}

// readScrubbing copies the data scrubbing settings into a.
func (a *projectAttributes) readScrubbing(ctx context.Context, project *rustrakapi.ProjectResponse) diag.Diagnostics {
	var diags diag.Diagnostics

	a.ScrubData = types.BoolValue(project.ScrubData)
	a.ScrubDefaults = types.BoolValue(project.ScrubDefaults)
	a.RelayPIIConfig = piiConfigValue(project.RelayPiiConfig)

	sensitiveFields, fieldDiags := fieldSet(ctx, project.SensitiveFields)
	diags.Append(fieldDiags...)

	a.SensitiveFields = sensitiveFields

	safeFields, fieldDiags := fieldSet(ctx, project.SafeFields)
	diags.Append(fieldDiags...)

	a.SafeFields = safeFields

	return diags
}

// fieldSet is a list of field names as a set. Rustrak keeps a name listed
// twice in the dashboard, which a set must not hold.
func fieldSet(ctx context.Context, fields []string) (types.Set, diag.Diagnostics) {
	unique := slices.Compact(slices.Sorted(slices.Values(fields)))
	if unique == nil {
		unique = []string{}
	}

	return types.SetValueFrom(ctx, types.StringType, unique)
}

// piiConfigValue is the stored rules in the form jsonencode gives them, so
// importing a project configured with jsonencode shows no change. Rules the
// configuration writes in another form stay as written: the attribute's type
// compares JSON by what it means.
func piiConfigValue(config nullable.Nullable[string]) jsontypes.Normalized {
	text := common.StringFromNullable(config)
	if text.IsNull() {
		return jsontypes.NewNormalizedNull()
	}

	return jsontypes.NewNormalizedValue(compactJSON(text.ValueString()))
}

// compactJSON is text with its keys sorted and without spaces, or text as it
// is when it is not JSON.
func compactJSON(text string) string {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()

	var value any
	if err := decoder.Decode(&value); err != nil {
		return text
	}

	compact, err := json.Marshal(value)
	if err != nil {
		return text
	}

	return string(compact)
}
