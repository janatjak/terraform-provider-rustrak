// SPDX-License-Identifier: MPL-2.0

package project

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func planWith(settings func(*resourceModel)) resourceModel {
	plan := resourceModel{
		projectAttributes: projectAttributes{
			Name:                       types.StringValue("API"),
			Slug:                       types.StringNull(),
			Platform:                   types.StringNull(),
			RateLimitPerMinute:         types.Int64Null(),
			RateLimitPerHour:           types.Int64Null(),
			ResolveAgeHours:            types.Int64Null(),
			DisabledProducts:           types.SetValueMust(types.StringType, []attr.Value{}),
			ScrubIPAddresses:           types.BoolValue(false),
			ScrubData:                  types.BoolValue(true),
			ScrubDefaults:              types.BoolValue(true),
			SensitiveFields:            types.SetValueMust(types.StringType, []attr.Value{}),
			SafeFields:                 types.SetValueMust(types.StringType, []attr.Value{}),
			RelayPIIConfig:             jsontypes.NewNormalizedNull(),
			ReplayRageClickIssues:      types.BoolValue(true),
			ReplayHydrationErrorIssues: types.BoolValue(true),
		},
		ForwardDSN:         types.StringNull(),
		ForwardEnabled:     types.BoolValue(true),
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
	want := `{"disabled_products":[],"rate_limit_per_hour":null,"rate_limit_per_minute":100,"relay_pii_config":"","replay_hydration_error_issues":true,"replay_rage_click_issues":true,"resolve_age":null,"safe_fields":[],"scrub_data":true,"scrub_defaults":true,"scrub_ip_addresses":false,"sensitive_fields":[]}`

	if got != want {
		t.Errorf("settingsRequest() = %s, want %s", got, want)
	}
}

// Rustrak takes scrub_ip_addresses only on update, so turning it on for a
// new project needs the follow-up request.
func TestSettingsRequestTurnsIPScrubbingOn(t *testing.T) {
	t.Parallel()

	plan := planWith(func(p *resourceModel) {
		p.ScrubIPAddresses = types.BoolValue(true)
	})

	body, needed, diags := settingsRequest(context.Background(), plan)
	if diags.HasError() {
		t.Fatal(diags)
	}

	if !needed {
		t.Error("a plan that scrubs IP addresses needs a follow-up update")
	}

	got := toJSON(t, body)
	want := `{"disabled_products":[],"rate_limit_per_hour":null,"rate_limit_per_minute":null,"relay_pii_config":"","replay_hydration_error_issues":true,"replay_rage_click_issues":true,"resolve_age":null,` +
		`"safe_fields":[],"scrub_data":true,"scrub_defaults":true,"scrub_ip_addresses":true,"sensitive_fields":[]}`

	if got != want {
		t.Errorf("settingsRequest() = %s, want %s", got, want)
	}
}

// The replay issues are on by default, and Rustrak takes them only on
// update, so turning one off for a new project needs the follow-up request.
func TestSettingsRequestTurnsReplayIssuesOff(t *testing.T) {
	t.Parallel()

	plan := planWith(func(p *resourceModel) {
		p.ReplayRageClickIssues = types.BoolValue(false)
	})

	body, needed, diags := settingsRequest(context.Background(), plan)
	if diags.HasError() {
		t.Fatal(diags)
	}

	if !needed {
		t.Error("a plan that turns rage click issues off needs a follow-up update")
	}

	got := toJSON(t, body)
	want := `{"disabled_products":[],"rate_limit_per_hour":null,"rate_limit_per_minute":null,` +
		`"relay_pii_config":"","replay_hydration_error_issues":true,"replay_rage_click_issues":false,"resolve_age":null,` +
		`"safe_fields":[],"scrub_data":true,"scrub_defaults":true,"scrub_ip_addresses":false,"sensitive_fields":[]}`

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

	body, diags := updateRequest(context.Background(), plan, planWith(nil))
	if diags.HasError() {
		t.Fatal(diags)
	}

	got := toJSON(t, body)
	want := `{"disabled_products":["logs"],"name":"API","rate_limit_per_hour":null,` +
		`"rate_limit_per_minute":null,"relay_pii_config":"","replay_hydration_error_issues":true,"replay_rage_click_issues":true,"resolve_age":null,"safe_fields":[],"scrub_data":true,"scrub_defaults":true,"scrub_ip_addresses":false,"sensitive_fields":[],"slug":"api"}`

	if got != want {
		t.Errorf("updateRequest() = %s, want %s", got, want)
	}
}

// Rustrak refuses a request that names the forwarding settings without
// client-keys:read, even as null, so they are sent only when they change.
func TestUpdateRequestSendsForwardingOnlyWhenItChanges(t *testing.T) {
	t.Parallel()

	const dsn = "https://key@sentry.example.com/42"

	forwarding := func(dsn types.String, enabled bool) resourceModel {
		return planWith(func(p *resourceModel) {
			p.ForwardDSN = dsn
			p.ForwardEnabled = types.BoolValue(enabled)
		})
	}

	testCases := []struct {
		name        string
		plan, state resourceModel
		want        string
	}{
		{
			name:  "unchanged",
			plan:  forwarding(types.StringValue(dsn), true),
			state: forwarding(types.StringValue(dsn), true),
			want:  `{"disabled_products":[],"name":"API","rate_limit_per_hour":null,"rate_limit_per_minute":null,"relay_pii_config":"","replay_hydration_error_issues":true,"replay_rage_click_issues":true,"resolve_age":null,"safe_fields":[],"scrub_data":true,"scrub_defaults":true,"scrub_ip_addresses":false,"sensitive_fields":[]}`,
		},
		{
			name:  "set",
			plan:  forwarding(types.StringValue(dsn), true),
			state: forwarding(types.StringNull(), true),
			want: `{"disabled_products":[],"forward_dsn":"` + dsn + `","name":"API","rate_limit_per_hour":null,` +
				`"rate_limit_per_minute":null,"relay_pii_config":"","replay_hydration_error_issues":true,"replay_rage_click_issues":true,"resolve_age":null,"safe_fields":[],"scrub_data":true,"scrub_defaults":true,"scrub_ip_addresses":false,"sensitive_fields":[]}`,
		},
		{
			name:  "removed and switched off",
			plan:  forwarding(types.StringNull(), false),
			state: forwarding(types.StringValue(dsn), true),
			want: `{"disabled_products":[],"forward_dsn":null,"forward_enabled":false,"name":"API",` +
				`"rate_limit_per_hour":null,"rate_limit_per_minute":null,"relay_pii_config":"","replay_hydration_error_issues":true,"replay_rage_click_issues":true,"resolve_age":null,"safe_fields":[],"scrub_data":true,"scrub_defaults":true,"scrub_ip_addresses":false,"sensitive_fields":[]}`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			body, diags := updateRequest(context.Background(), tc.plan, tc.state)
			if diags.HasError() {
				t.Fatal(diags)
			}

			if got := toJSON(t, body); got != tc.want {
				t.Errorf("updateRequest() =\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// The DSNs Rustrak accepts to forward to (parse_dsn in ingest/forward.rs).
func TestIsSentryDSN(t *testing.T) {
	t.Parallel()

	tests := map[string]bool{
		"https://key@sentry.io/42":                             true,
		"https://key@sentry.example.com/42/":                   true,
		"https://key@sentry.example.com/42?foo=bar":            true,
		"https://key:secret@sentry.example.com:9000/prefix/42": true,
		"http://key@127.0.0.1/1":                               true,
		"https://sentry.io/42":                                 false,
		"https://key@sentry.io":                                false,
		"https://key@sentry.io/":                               false,
		"https://key@sentry.io/project":                        false,
		"ftp://key@sentry.io/42":                               false,
		"key@sentry.io/42":                                     false,
	}

	for dsn, want := range tests {
		if got := isSentryDSN(dsn); got != want {
			t.Errorf("isSentryDSN(%q) = %v, want %v", dsn, got, want)
		}
	}
}
