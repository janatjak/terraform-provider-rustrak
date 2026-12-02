// SPDX-License-Identifier: MPL-2.0

package apitoken

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

func TestRequestLeavesOutWhatTheCreatingTokenFillsIn(t *testing.T) {
	t.Parallel()

	tests := map[string]model{
		"null": {
			Description: types.StringNull(),
			Permissions: types.SetNull(common.PermissionObjectType()),
			ProjectIDs:  types.SetNull(types.Int64Type),
			ExpiresAt:   timetypes.NewRFC3339Null(),
		},
		"unknown": {
			Description: types.StringNull(),
			Permissions: types.SetUnknown(common.PermissionObjectType()),
			ProjectIDs:  types.SetUnknown(types.Int64Type),
			ExpiresAt:   timetypes.NewRFC3339Unknown(),
		},
	}
	for name, plan := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := marshalRequest(t, plan); got != `{}` {
				t.Errorf("request() = %s, want {}", got)
			}
		})
	}
}

// An empty set must reach Rustrak as [], which gives nothing; left out, the
// token would get everything the creating token holds.
func TestRequestSendsEmptySetsAsEmptyLists(t *testing.T) {
	t.Parallel()

	plan := model{
		Description: types.StringNull(),
		Permissions: types.SetValueMust(common.PermissionObjectType(), []attr.Value{}),
		ProjectIDs:  types.SetValueMust(types.Int64Type, []attr.Value{}),
		ExpiresAt:   timetypes.NewRFC3339Null(),
	}

	if got, want := marshalRequest(t, plan), `{"permissions":[],"project_ids":[]}`; got != want {
		t.Errorf("request() = %s, want %s", got, want)
	}
}

func TestRequestSendsWhatIsSet(t *testing.T) {
	t.Parallel()

	permission := types.ObjectValueMust(common.PermissionObjectType().AttrTypes, map[string]attr.Value{
		"resource": types.StringValue("source-maps"),
		"action":   types.StringValue("create"),
	})
	plan := model{
		Description: types.StringValue("CI"),
		Permissions: types.SetValueMust(common.PermissionObjectType(), []attr.Value{permission}),
		ProjectIDs:  types.SetValueMust(types.Int64Type, []attr.Value{types.Int64Value(7)}),
		ExpiresAt:   timetypes.NewRFC3339ValueMust("2027-03-01T10:00:00+02:00"),
	}

	got := marshalRequest(t, plan)
	want := `{"description":"CI","expires_at":"2027-03-01T10:00:00+02:00",` +
		`"permissions":[{"action":"create","resource":"source-maps"}],"project_ids":[7]}`

	if got != want {
		t.Errorf("request() =\n%s\nwant\n%s", got, want)
	}
}

func marshalRequest(t *testing.T, plan model) string {
	t.Helper()

	body, diags := request(context.Background(), plan)
	if diags.HasError() {
		t.Fatalf("request() diagnostics: %v", diags)
	}

	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestExpiresAtKeepsTheConfiguredOffset(t *testing.T) {
	t.Parallel()

	stored := nullable.NewNullableWithValue(time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC))

	tests := map[string]struct {
		prior timetypes.RFC3339
		want  string
	}{
		"same instant, other offset": {timetypes.NewRFC3339ValueMust("2027-03-01T10:00:00+02:00"), "2027-03-01T10:00:00+02:00"},
		"other instant":              {timetypes.NewRFC3339ValueMust("2027-03-01T10:00:00Z"), "2027-03-01T08:00:00Z"},
		"unknown":                    {timetypes.NewRFC3339Unknown(), "2027-03-01T08:00:00Z"},
		"null":                       {timetypes.NewRFC3339Null(), "2027-03-01T08:00:00Z"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := expiresAtFromAPI(tc.prior, stored).ValueString(); got != tc.want {
				t.Errorf("expiresAtFromAPI() = %q, want %q", got, tc.want)
			}
		})
	}
}
