// SPDX-License-Identifier: MPL-2.0

// Package apitoken implements the rustrak_api_token resource.
package apitoken

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// model is the state of a rustrak_api_token. Permissions, projects and the
// expiry are sets and values rather than Go slices because they are unknown
// in the plan when left out: Rustrak fills them in from the creating token.
type model struct {
	ID            types.Int64       `tfsdk:"id"`
	Description   types.String      `tfsdk:"description"`
	Permissions   types.Set         `tfsdk:"permissions"`
	ProjectIDs    types.Set         `tfsdk:"project_ids"`
	ExpiresAt     timetypes.RFC3339 `tfsdk:"expires_at"`
	Token         types.String      `tfsdk:"token"`
	TokenPrefix   types.String      `tfsdk:"token_prefix"`
	UserID        types.Int64       `tfsdk:"user_id"`
	ParentTokenID types.Int64       `tfsdk:"parent_token_id"`
}

// request builds the body that creates the planned token. A null or unknown
// set is left out, so Rustrak fills it in; an empty set is sent as `[]`,
// which gives nothing.
func request(ctx context.Context, plan model) (rustrakapi.CreateAuthToken, diag.Diagnostics) {
	var diags diag.Diagnostics

	body := rustrakapi.CreateAuthToken{Description: common.OptionalString(plan.Description)}

	if known(plan.Permissions) {
		var permissions []common.PermissionModel

		diags.Append(plan.Permissions.ElementsAs(ctx, &permissions, false)...)
		body.Permissions = nullable.NewNullableWithValue(common.PermissionsToAPI(permissions))
	}

	if known(plan.ProjectIDs) {
		var projectIDs []int64

		diags.Append(plan.ProjectIDs.ElementsAs(ctx, &projectIDs, false)...)
		body.ProjectIds = nullable.NewNullableWithValue(projectIDs32(projectIDs))
	}

	if !plan.ExpiresAt.IsNull() && !plan.ExpiresAt.IsUnknown() {
		expiresAt, moreDiags := plan.ExpiresAt.ValueRFC3339Time()
		diags.Append(moreDiags...)

		body.ExpiresAt = nullable.NewNullableWithValue(expiresAt)
	}

	return body, diags
}

func known(value types.Set) bool {
	return !value.IsNull() && !value.IsUnknown()
}

// projectIDs32 narrows project IDs; the schema keeps them within int32.
func projectIDs32(projectIDs []int64) []int32 {
	result := make([]int32, 0, len(projectIDs))
	for _, id := range projectIDs {
		result = append(result, int32(id))
	}

	return result
}

// readFrom copies a token returned by the API into m. The API never returns
// the token's value, so m.Token is left as it is.
func (m *model) readFrom(ctx context.Context, token *rustrakapi.AuthTokenResponse) diag.Diagnostics {
	permissions, diags := permissionsFromAPI(ctx, token.Permissions)

	projectIDs, moreDiags := projectIDsFromAPI(ctx, token.ProjectIds)
	diags.Append(moreDiags...)

	m.ID = types.Int64Value(int64(token.Id))
	m.Description = common.StringFromNullable(token.Description)
	m.Permissions = permissions
	m.ProjectIDs = projectIDs
	m.ExpiresAt = expiresAtFromAPI(m.ExpiresAt, token.ExpiresAt)
	m.TokenPrefix = types.StringValue(token.TokenPrefix)
	m.UserID = int64FromNullable32(token.UserId)
	m.ParentTokenID = int64FromNullable32(token.ParentTokenId)

	return diags
}

// permissionsFromAPI keeps the difference between null (everything its
// owner may do) and an empty list (nothing).
func permissionsFromAPI(ctx context.Context, permissions nullable.Nullable[[]rustrakapi.Permission]) (types.Set, diag.Diagnostics) {
	if !permissions.IsSpecified() || permissions.IsNull() {
		return types.SetNull(common.PermissionObjectType()), nil
	}

	return types.SetValueFrom(ctx, common.PermissionObjectType(), common.PermissionsFromAPI(permissions.MustGet()))
}

// projectIDsFromAPI keeps the difference between null (every project its
// owner reaches) and an empty list (none).
func projectIDsFromAPI(ctx context.Context, projectIDs nullable.Nullable[[]int32]) (types.Set, diag.Diagnostics) {
	if !projectIDs.IsSpecified() || projectIDs.IsNull() {
		return types.SetNull(types.Int64Type), nil
	}

	return types.SetValueFrom(ctx, types.Int64Type, projectIDs.MustGet())
}

// expiresAtFromAPI keeps prior when it names the same instant: Rustrak
// answers in UTC, and an expiry configured with another offset must not
// show a difference. timetypes' own semantic equality compares offsets too.
func expiresAtFromAPI(prior timetypes.RFC3339, expiresAt nullable.Nullable[time.Time]) timetypes.RFC3339 {
	if !expiresAt.IsSpecified() || expiresAt.IsNull() {
		return timetypes.NewRFC3339Null()
	}

	stored := expiresAt.MustGet()

	if !prior.IsNull() && !prior.IsUnknown() {
		if planned, diags := prior.ValueRFC3339Time(); !diags.HasError() && planned.Equal(stored) {
			return prior
		}
	}

	return timetypes.NewRFC3339TimeValue(stored)
}

func int64FromNullable32(value nullable.Nullable[int32]) types.Int64 {
	if !value.IsSpecified() || value.IsNull() {
		return types.Int64Null()
	}

	return types.Int64Value(int64(value.MustGet()))
}
