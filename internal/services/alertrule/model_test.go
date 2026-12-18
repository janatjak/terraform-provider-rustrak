// SPDX-License-Identifier: MPL-2.0

package alertrule

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func TestCreateRequest(t *testing.T) {
	t.Parallel()

	plan := resourceModel{
		Name:            types.StringValue("New errors"),
		AlertTypes:      stringSet([]string{"resolved", "new_issue"}),
		Enabled:         types.BoolValue(true),
		MinLevel:        types.StringValue("error"),
		Environments:    types.SetValueMust(types.StringType, []attr.Value{types.StringValue("production")}),
		MinEvents:       types.Int64Null(),
		CooldownMinutes: types.Int64Value(30),
		Channels: []channelModel{
			{
				ChannelID: types.Int64Value(4),
				Email: &emailRouting{Recipients: types.SetValueMust(types.StringType, []attr.Value{
					types.StringValue("ops@example.com"),
				})},
			},
			{
				ChannelID: types.Int64Value(5),
				Slack: &slackRouting{
					Channel: types.StringValue("#api"), Username: types.StringNull(), IconEmoji: types.StringNull(),
				},
			},
			{ChannelID: types.Int64Value(6)},
		},
	}

	body, diags := createRequest(context.Background(), plan)
	if diags.HasError() {
		t.Fatal(diags)
	}

	got, _ := json.Marshal(body)
	want := `{"alert_types":["new_issue","resolved"],"channels":[` +
		`{"integration_id":4,"routing_override":{"recipients":["ops@example.com"]}},` +
		`{"integration_id":5,"routing_override":{"channel":"#api"}},` +
		`{"integration_id":6,"routing_override":{}}],` +
		`"conditions":{"environments":["production"],"min_level":"error"},` +
		`"cooldown_minutes":30,"name":"New errors"}`

	if string(got) != want {
		t.Errorf("createRequest() =\n%s\nwant\n%s", got, want)
	}
}

func TestChannelFromAPIDetectsTheRoutingKind(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		routing map[string]any
		check   func(channelModel) bool
	}{
		"email":   {map[string]any{"recipients": []any{"a@example.com"}}, func(c channelModel) bool { return c.Email != nil }},
		"slack":   {map[string]any{"icon_emoji": ":fire:"}, func(c channelModel) bool { return c.Slack != nil }},
		"webhook": {map[string]any{"extra_headers": map[string]any{"X": "1"}}, func(c channelModel) bool { return c.Webhook != nil }},
		"none": {map[string]any{}, func(c channelModel) bool {
			return c.Email == nil && c.Slack == nil && c.Webhook == nil
		}},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model, err := channelFromAPI(rustrakapi.AlertRuleChannelInput{IntegrationId: 1, RoutingOverride: &tc.routing})
			if err != nil {
				t.Fatal(err)
			}

			if !tc.check(model) {
				t.Errorf("routing %v was read as %+v", tc.routing, model)
			}
		})
	}
}

// Rustrak replaces the conditions whole: a condition a newer Rustrak adds
// (future_condition here) must survive an update, while one
// this provider manages and the plan leaves out must be removed.
func TestUpdateRequestKeepsConditionsItDoesNotManage(t *testing.T) {
	t.Parallel()

	plan := resourceModel{
		Name:            types.StringValue("New errors"),
		AlertTypes:      stringSet([]string{"new_issue"}),
		Enabled:         types.BoolValue(true),
		MinLevel:        types.StringValue("error"),
		Environments:    types.SetValueMust(types.StringType, []attr.Value{types.StringValue("production")}),
		MinEvents:       types.Int64Null(),
		IssueType:       &issueType{Value: types.StringValue("uptime_domain_failure"), Include: types.BoolValue(false)},
		CooldownMinutes: types.Int64Value(30),
	}
	stored := map[string]any{
		"min_level":        "warning",
		"min_events":       float64(5),
		"environments":     []any{"staging"},
		"issue_type":       map[string]any{"include": true, "value": "error"},
		"future_condition": map[string]any{"value": "kept"},
	}

	body, diags := updateRequest(context.Background(), plan, stored)
	if diags.HasError() {
		t.Fatal(diags)
	}

	got, _ := json.Marshal(body.Conditions)
	want := `{"environments":["production"],"future_condition":{"value":"kept"},` +
		`"issue_type":{"include":false,"value":"uptime_domain_failure"},"min_level":"error"}`

	if string(got) != want {
		t.Errorf("conditions =\n%s\nwant\n%s", got, want)
	}

	if stored["min_events"] != float64(5) {
		t.Error("updateRequest changed the stored conditions")
	}
}

// A rule left without an issue_type condition sends none, and Rustrak reads
// that as every type.
func TestUpdateRequestRemovesIssueType(t *testing.T) {
	t.Parallel()

	plan := resourceModel{
		Name:            types.StringValue("Everything"),
		AlertTypes:      stringSet([]string{"new_issue"}),
		Enabled:         types.BoolValue(true),
		MinLevel:        types.StringNull(),
		Environments:    types.SetValueMust(types.StringType, nil),
		MinEvents:       types.Int64Null(),
		CooldownMinutes: types.Int64Value(0),
	}
	stored := map[string]any{"issue_type": map[string]any{"include": true, "value": "error"}}

	body, diags := updateRequest(context.Background(), plan, stored)
	if diags.HasError() {
		t.Fatal(diags)
	}

	got, _ := json.Marshal(body.Conditions)
	if want := `{"environments":[]}`; string(got) != want {
		t.Errorf("conditions = %s, want %s", got, want)
	}
}

// Rustrak before 0.40 returns the trigger as alert_type, which the
// generated client does not read: the rule arrives without triggers.
func TestReadFromRefusesARuleWithoutTriggers(t *testing.T) {
	t.Parallel()

	var model resourceModel

	diags := model.readFrom(&rustrakapi.AlertRuleResponse{Id: 7, ProjectId: 1, Name: "New errors"})
	if !diags.HasError() {
		t.Fatal("readFrom() accepted a rule without alert_types")
	}

	if !model.ID.IsNull() {
		t.Error("readFrom() filled in a rule it refused")
	}
}
