// SPDX-License-Identifier: MPL-2.0

// Package alertrule implements the rustrak_alert_rule resource.
package alertrule

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// resourceModel is the state of a rustrak_alert_rule resource. Rustrak keeps
// min_level, environments and min_events in one conditions object; they are
// separate attributes here.
type resourceModel struct {
	ID              types.Int64    `tfsdk:"id"`
	ProjectID       types.Int64    `tfsdk:"project_id"`
	Name            types.String   `tfsdk:"name"`
	AlertTypes      types.Set      `tfsdk:"alert_types"`
	Enabled         types.Bool     `tfsdk:"enabled"`
	MinLevel        types.String   `tfsdk:"min_level"`
	Environments    types.Set      `tfsdk:"environments"`
	MinEvents       types.Int64    `tfsdk:"min_events"`
	IssueType       *issueType     `tfsdk:"issue_type"`
	CooldownMinutes types.Int64    `tfsdk:"cooldown_minutes"`
	Channels        []channelModel `tfsdk:"channels"`
}

// channelModel is one channel a rule notifies, with optional routing that
// overrides the channel's own settings for this rule.
type channelModel struct {
	ChannelID types.Int64     `tfsdk:"channel_id"`
	Email     *emailRouting   `tfsdk:"email"`
	Slack     *slackRouting   `tfsdk:"slack"`
	Webhook   *webhookRouting `tfsdk:"webhook"`
}

type emailRouting struct {
	Recipients types.Set `tfsdk:"recipients"`
}

type slackRouting struct {
	Channel   types.String `tfsdk:"channel"`
	Username  types.String `tfsdk:"username"`
	IconEmoji types.String `tfsdk:"icon_emoji"`
}

type webhookRouting struct {
	URL          types.String `tfsdk:"url"`
	ExtraHeaders types.Map    `tfsdk:"extra_headers"`
}

// identityModel identifies a rule for import blocks and resource identity.
type identityModel struct {
	ProjectID types.Int64 `tfsdk:"project_id"`
	ID        types.Int64 `tfsdk:"id"`
}

// conditions is the JSON shape of a rule's conditions (RuleConditions in
// Rustrak).
type conditions struct {
	MinLevel     *string             `json:"min_level,omitempty"`
	Environments []string            `json:"environments"`
	MinEvents    *int64              `json:"min_events,omitempty"`
	IssueType    *issueTypeCondition `json:"issue_type,omitempty"`
}

// issueTypeCondition is Sentry's IssueTypeFilter: the issue's type is, or
// with include false is not, value.
type issueTypeCondition struct {
	Include bool   `json:"include"`
	Value   string `json:"value"`
}

// issueType is the issue_type attribute.
type issueType struct {
	Value   types.String `tfsdk:"value"`
	Include types.Bool   `tfsdk:"include"`
}

// routing is the JSON shape of a routing override; only the fields of the
// channel's provider type are set.
type routing struct {
	Recipients   []string          `json:"recipients,omitempty"`
	Channel      *string           `json:"channel,omitempty"`
	Username     *string           `json:"username,omitempty"`
	IconEmoji    *string           `json:"icon_emoji,omitempty"`
	URL          *string           `json:"url,omitempty"`
	ExtraHeaders map[string]string `json:"extra_headers,omitempty"`
}

// createRequest holds everything Rustrak accepts when creating a rule.
func createRequest(ctx context.Context, plan resourceModel) (rustrakapi.CreateAlertRule, diag.Diagnostics) {
	conditionsObject, diags := conditionsFromPlan(ctx, plan)

	alertTypes, typeDiags := alertTypesFromPlan(ctx, plan.AlertTypes)
	diags.Append(typeDiags...)

	channels, channelDiags := channelsFromPlan(ctx, plan.Channels)
	diags.Append(channelDiags...)

	cooldown := int32(plan.CooldownMinutes.ValueInt64())

	return rustrakapi.CreateAlertRule{
		Name:            plan.Name.ValueString(),
		AlertTypes:      alertTypes,
		Conditions:      &conditionsObject,
		CooldownMinutes: &cooldown,
		Channels:        &channels,
	}, diags
}

// conditionKeys are the conditions this provider version manages.
var conditionKeys = []string{"min_level", "environments", "min_events", "issue_type"}

// updateRequest holds the full desired state of a rule. Rustrak replaces
// the conditions whole, so the planned ones are laid over the stored ones:
// conditions a newer Rustrak added keep their value.
func updateRequest(ctx context.Context, plan resourceModel, storedConditions map[string]any) (rustrakapi.UpdateAlertRule, diag.Diagnostics) {
	create, diags := createRequest(ctx, plan)
	conditions := common.MergeObject(storedConditions, *create.Conditions, conditionKeys...)

	return rustrakapi.UpdateAlertRule{
		Name:            nullable.NewNullableWithValue(create.Name),
		AlertTypes:      nullable.NewNullableWithValue(create.AlertTypes),
		IsEnabled:       nullable.NewNullableWithValue(plan.Enabled.ValueBool()),
		Conditions:      nullable.NewNullableWithValue(conditions),
		CooldownMinutes: nullable.NewNullableWithValue(*create.CooldownMinutes),
		Channels:        nullable.NewNullableWithValue(*create.Channels),
	}, diags
}

// alertTypesFromPlan returns the rule's triggers. Rustrak keeps them in the
// order given, so they are sorted for a request that does not depend on how
// the set happens to be ordered.
func alertTypesFromPlan(ctx context.Context, set types.Set) ([]rustrakapi.AlertType, diag.Diagnostics) {
	var names []string

	diags := common.ElementsAs(ctx, set, &names)
	slices.Sort(names)

	alertTypes := make([]rustrakapi.AlertType, 0, len(names))
	for _, name := range names {
		alertTypes = append(alertTypes, rustrakapi.AlertType(name))
	}

	return alertTypes, diags
}

func conditionsFromPlan(ctx context.Context, plan resourceModel) (map[string]any, diag.Diagnostics) {
	value := conditions{
		MinLevel:     common.StringPointer(plan.MinLevel),
		MinEvents:    common.Int64Pointer(plan.MinEvents),
		IssueType:    issueTypeFromPlan(plan.IssueType),
		Environments: []string{},
	}

	diags := common.ElementsAs(ctx, plan.Environments, &value.Environments)
	if diags.HasError() {
		return nil, diags
	}

	object, err := common.ToObject(value)
	if err != nil {
		diags.AddError("Unable to encode the alert rule conditions", err.Error())
	}

	return object, diags
}

func issueTypeFromPlan(value *issueType) *issueTypeCondition {
	if value == nil {
		return nil
	}

	return &issueTypeCondition{Include: value.Include.ValueBool(), Value: value.Value.ValueString()}
}

func issueTypeFromAPI(value *issueTypeCondition) *issueType {
	if value == nil {
		return nil
	}

	return &issueType{Value: types.StringValue(value.Value), Include: types.BoolValue(value.Include)}
}

func channelsFromPlan(ctx context.Context, channels []channelModel) ([]rustrakapi.AlertRuleChannelInput, diag.Diagnostics) {
	var diags diag.Diagnostics

	result := make([]rustrakapi.AlertRuleChannelInput, 0, len(channels))

	for _, channel := range channels {
		value, routingDiags := routingFromPlan(ctx, channel)
		if diags.Append(routingDiags...); diags.HasError() {
			return nil, diags
		}

		object, err := common.ToObject(value)
		if err != nil {
			diags.AddError("Unable to encode an alert rule routing override", err.Error())
			return nil, diags
		}

		result = append(result, rustrakapi.AlertRuleChannelInput{
			IntegrationId:   int32(channel.ChannelID.ValueInt64()),
			RoutingOverride: &object,
		})
	}

	return result, diags
}

func routingFromPlan(ctx context.Context, channel channelModel) (routing, diag.Diagnostics) {
	var (
		value routing
		diags diag.Diagnostics
	)

	switch {
	case channel.Email != nil:
		diags = common.ElementsAs(ctx, channel.Email.Recipients, &value.Recipients)

	case channel.Slack != nil:
		value.Channel = common.StringPointer(channel.Slack.Channel)
		value.Username = common.StringPointer(channel.Slack.Username)
		value.IconEmoji = common.StringPointer(channel.Slack.IconEmoji)

	case channel.Webhook != nil:
		value.URL = common.StringPointer(channel.Webhook.URL)
		diags = common.ElementsAs(ctx, channel.Webhook.ExtraHeaders, &value.ExtraHeaders)
	}

	return value, diags
}

// readFrom copies a rule returned by the API into m.
func (m *resourceModel) readFrom(rule *rustrakapi.AlertRuleResponse) diag.Diagnostics {
	var diags diag.Diagnostics

	// Rustrak refuses a rule without triggers, so none means a server from
	// before 0.40, which returns the one trigger as alert_type.
	if len(rule.AlertTypes) == 0 {
		diags.AddError("Rustrak returned an alert rule without alert_types",
			fmt.Sprintf("Rustrak before 0.40 returns a rule's trigger as alert_type, which this provider does not "+
				"read. Upgrade Rustrak to %s or later.", client.MinServerVersion))

		return diags
	}

	m.ID = types.Int64Value(int64(rule.Id))
	m.ProjectID = types.Int64Value(int64(rule.ProjectId))
	m.Name = types.StringValue(rule.Name)
	m.AlertTypes = alertTypesFromAPI(rule.AlertTypes)
	m.Enabled = types.BoolValue(rule.IsEnabled)
	m.CooldownMinutes = types.Int64Value(int64(rule.CooldownMinutes))

	var stored conditions
	if err := common.FromObject(rule.Conditions, &stored); err != nil {
		diags.AddError("Unable to read the alert rule conditions", err.Error())
		return diags
	}

	m.MinLevel = types.StringPointerValue(stored.MinLevel)
	m.MinEvents = types.Int64PointerValue(stored.MinEvents)
	m.IssueType = issueTypeFromAPI(stored.IssueType)
	m.Environments = stringSet(stored.Environments)

	m.Channels = make([]channelModel, 0, len(rule.Channels))
	for _, channel := range rule.Channels {
		model, err := channelFromAPI(channel)
		if err != nil {
			diags.AddError("Unable to read an alert rule routing override", err.Error())
			return diags
		}

		m.Channels = append(m.Channels, model)
	}

	return diags
}

// channelFromAPI rebuilds a channel entry. The routing override does not
// name the channel's provider type, so its keys tell which one it is.
func channelFromAPI(channel rustrakapi.AlertRuleChannelInput) (channelModel, error) {
	model := channelModel{ChannelID: types.Int64Value(int64(channel.IntegrationId))}

	if channel.RoutingOverride == nil {
		return model, nil
	}

	var value routing
	if err := common.FromObject(*channel.RoutingOverride, &value); err != nil {
		return model, err
	}

	switch {
	case value.Recipients != nil:
		model.Email = &emailRouting{Recipients: stringSet(value.Recipients)}

	case value.URL != nil || value.ExtraHeaders != nil:
		model.Webhook = &webhookRouting{
			URL:          types.StringPointerValue(value.URL),
			ExtraHeaders: stringMap(value.ExtraHeaders),
		}

	case value.Channel != nil || value.Username != nil || value.IconEmoji != nil:
		model.Slack = &slackRouting{
			Channel:   types.StringPointerValue(value.Channel),
			Username:  types.StringPointerValue(value.Username),
			IconEmoji: types.StringPointerValue(value.IconEmoji),
		}
	}

	return model, nil
}

func alertTypesFromAPI(alertTypes []rustrakapi.AlertType) types.Set {
	names := make([]string, 0, len(alertTypes))
	for _, alertType := range alertTypes {
		names = append(names, string(alertType))
	}

	return stringSet(names)
}

func stringSet(values []string) types.Set {
	elements := make([]attr.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, types.StringValue(value))
	}

	return types.SetValueMust(types.StringType, elements)
}

func stringMap(values map[string]string) types.Map {
	if values == nil {
		return types.MapNull(types.StringType)
	}

	elements := make(map[string]attr.Value, len(values))
	for key, value := range values {
		elements[key] = types.StringValue(value)
	}

	return types.MapValueMust(types.StringType, elements)
}
