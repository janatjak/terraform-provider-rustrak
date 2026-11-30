// SPDX-License-Identifier: MPL-2.0

package project

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func planWith(settings func(*resourceModel)) resourceModel {
	plan := resourceModel{
		projectAttributes: projectAttributes{
			Name:               types.StringValue("API"),
			Slug:               types.StringNull(),
			Platform:           types.StringNull(),
			RateLimitPerMinute: types.Int64Null(),
			RateLimitPerHour:   types.Int64Null(),
			ResolveAge:         types.Int64Null(),
			DisabledProducts:   types.SetValueMust(types.StringType, []attr.Value{}),
		},
		DeletionProtection: types.BoolValue(true),
	}

	if settings != nil {
		settings(&plan)
	}

	return plan
}

func toJSON(t *testing.T, value any) string {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestCreateRequestLeavesOutUnsetFields(t *testing.T) {
	t.Parallel()

	got := toJSON(t, createRequest(planWith(nil)))

	if want := `{"name":"API"}`; got != want {
		t.Errorf("createRequest() = %s, want %s", got, want)
	}
}

func TestSettingsRequestIsSkippedWithoutSettings(t *testing.T) {
	t.Parallel()

	_, needed, diags := settingsRequest(context.Background(), planWith(nil))
	if diags.HasError() {
		t.Fatal(diags)
	}

	if needed {
		t.Error("a plan without settings must not need a follow-up update")
	}
}

func TestSettingsRequestSendsNullForUnsetSettings(t *testing.T) {
	t.Parallel()

	plan := planWith(func(p *resourceModel) {
		p.RateLimitPerMinute = types.Int64Value(100)
	})

	body, needed, diags := settingsRequest(context.Background(), plan)
	if diags.HasError() {
		t.Fatal(diags)
	}

	if !needed {
		t.Error("a plan with a rate limit needs a follow-up update")
	}

	got := toJSON(t, body)
	want := `{"disabled_products":[],"rate_limit_per_hour":null,"rate_limit_per_minute":100,"resolve_age":null}`

	if got != want {
		t.Errorf("settingsRequest() = %s, want %s", got, want)
	}
}

func TestUpdateRequestLeavesOutUnsetSlugAndPlatform(t *testing.T) {
	t.Parallel()

	plan := planWith(func(p *resourceModel) {
		p.Slug = types.StringValue("api")
		p.DisabledProducts = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("logs")})
	})

	body, diags := updateRequest(context.Background(), plan)
	if diags.HasError() {
		t.Fatal(diags)
	}

	got := toJSON(t, body)
	want := `{"disabled_products":["logs"],"name":"API","rate_limit_per_hour":null,` +
		`"rate_limit_per_minute":null,"resolve_age":null,"slug":"api"}`

	if got != want {
		t.Errorf("updateRequest() = %s, want %s", got, want)
	}
}
