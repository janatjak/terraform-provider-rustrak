// SPDX-License-Identifier: MPL-2.0

// Package alertchannel implements the rustrak_alert_channel resource and data
// source.
package alertchannel

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// resourceModel is the state of a rustrak_alert_channel resource. Exactly one
// of the channel kinds is set.
type resourceModel struct {
	ID               types.Int64         `tfsdk:"id"`
	Name             types.String        `tfsdk:"name"`
	Enabled          types.Bool          `tfsdk:"enabled"`
	Webhook          *webhookModel       `tfsdk:"webhook"`
	CustomWebhook    *customWebhookModel `tfsdk:"custom_webhook"`
	Email            *emailModel         `tfsdk:"email"`
	SlackWebhook     *slackWebhookModel  `tfsdk:"slack_webhook"`
	SlackBot         *slackBotModel      `tfsdk:"slack_bot"`
	SecretsWOVersion types.Int64         `tfsdk:"secrets_wo_version"`
}

type webhookModel struct {
	URL       types.String `tfsdk:"url"`
	SecretWO  types.String `tfsdk:"secret_wo"`
	HeadersWO types.Map    `tfsdk:"headers_wo"`
}

type customWebhookModel struct {
	URL       types.String `tfsdk:"url"`
	Template  types.String `tfsdk:"template"`
	SecretWO  types.String `tfsdk:"secret_wo"`
	HeadersWO types.Map    `tfsdk:"headers_wo"`
}

type emailModel struct {
	SMTPHost       types.String `tfsdk:"smtp_host"`
	SMTPPort       types.Int64  `tfsdk:"smtp_port"`
	SMTPUsername   types.String `tfsdk:"smtp_username"`
	SMTPPasswordWO types.String `tfsdk:"smtp_password_wo"`
	FromAddress    types.String `tfsdk:"from_address"`
}

type slackWebhookModel struct {
	WebhookURL types.String `tfsdk:"webhook_url"`
}

type slackBotModel struct {
	TokenWO   types.String `tfsdk:"token_wo"`
	Channel   types.String `tfsdk:"channel"`
	Username  types.String `tfsdk:"username"`
	IconEmoji types.String `tfsdk:"icon_emoji"`
}

// The credential objects Rustrak stores per provider type (models/alert.rs).
// When secrets are sent, an unconfigured one is sent as null, which clears it.

type webhookCredentials struct {
	URL      *string            `json:"url,omitempty"`
	Template *string            `json:"template,omitempty"`
	Secret   *string            `json:"secret"`
	Headers  *map[string]string `json:"headers"`
}

type emailCredentials struct {
	SMTPHost     *string `json:"smtp_host,omitempty"`
	SMTPPort     *int64  `json:"smtp_port,omitempty"`
	SMTPUsername *string `json:"smtp_username,omitempty"`
	SMTPPassword *string `json:"smtp_password"`
	FromAddress  *string `json:"from_address,omitempty"`
}

type slackCredentials struct {
	Method     string  `json:"method"`
	WebhookURL *string `json:"webhook_url,omitempty"`
	Token      *string `json:"token,omitempty"`
	Channel    *string `json:"channel,omitempty"`
	Username   *string `json:"username,omitempty"`
	IconEmoji  *string `json:"icon_emoji,omitempty"`
}

const (
	slackMethodWebhook  = "webhook"
	slackMethodBotToken = "bot_token"
)

// secretMask is what Rustrak returns in place of a value it does not show.
const secretMask = "****"

// providerType returns the Rustrak provider type the model describes, or ""
// when no channel kind is set.
func (m *resourceModel) providerType() rustrakapi.ProviderType {
	switch {
	case m.Webhook != nil:
		return rustrakapi.ProviderTypeWebhook

	case m.CustomWebhook != nil:
		return rustrakapi.ProviderTypeCustomWebhook

	case m.Email != nil:
		return rustrakapi.ProviderTypeEmail

	case m.SlackWebhook != nil, m.SlackBot != nil:
		return rustrakapi.ProviderTypeSlack
	}

	return ""
}

// kindAttribute names the attribute that holds the channel kind.
func (m *resourceModel) kindAttribute() string {
	switch {
	case m.Webhook != nil:
		return "webhook"

	case m.CustomWebhook != nil:
		return "custom_webhook"

	case m.Email != nil:
		return "email"

	case m.SlackWebhook != nil:
		return "slack_webhook"
	}

	return "slack_bot"
}

// secretKeys are the credential keys Rustrak treats as secrets, per provider
// type: it never returns them, and an update that leaves one out keeps the
// stored value.
var secretKeys = map[rustrakapi.ProviderType][]string{
	rustrakapi.ProviderTypeWebhook:       {"secret", "headers"},
	rustrakapi.ProviderTypeCustomWebhook: {"secret", "headers"},
	rustrakapi.ProviderTypeEmail:         {"smtp_password"},
	rustrakapi.ProviderTypeSlack:         {"token"},
}

// credentials builds the credentials object Rustrak expects from the plan.
// Write-only secrets are never part of a plan, so they come from config.
// Without withSecrets they are left out, and Rustrak keeps the stored ones.
func credentials(ctx context.Context, plan, config resourceModel, withSecrets bool) (map[string]any, diag.Diagnostics) {
	var (
		value any
		diags diag.Diagnostics
	)

	switch {
	case plan.Webhook != nil:
		value, diags = webhookFromPlan(ctx, plan.Webhook.URL, types.StringNull(), config.Webhook.SecretWO, config.Webhook.HeadersWO)

	case plan.CustomWebhook != nil:
		value, diags = webhookFromPlan(ctx, plan.CustomWebhook.URL, plan.CustomWebhook.Template,
			config.CustomWebhook.SecretWO, config.CustomWebhook.HeadersWO)

	case plan.Email != nil:
		value = emailCredentials{
			SMTPHost:     common.StringPointer(plan.Email.SMTPHost),
			SMTPPort:     common.Int64Pointer(plan.Email.SMTPPort),
			SMTPUsername: common.StringPointer(plan.Email.SMTPUsername),
			SMTPPassword: common.StringPointer(config.Email.SMTPPasswordWO),
			FromAddress:  common.StringPointer(plan.Email.FromAddress),
		}

	case plan.SlackWebhook != nil:
		value = slackCredentials{
			Method:     slackMethodWebhook,
			WebhookURL: common.StringPointer(plan.SlackWebhook.WebhookURL),
		}

	case plan.SlackBot != nil:
		value = slackCredentials{
			Method:    slackMethodBotToken,
			Token:     common.StringPointer(config.SlackBot.TokenWO),
			Channel:   common.StringPointer(plan.SlackBot.Channel),
			Username:  common.StringPointer(plan.SlackBot.Username),
			IconEmoji: common.StringPointer(plan.SlackBot.IconEmoji),
		}
	}

	if diags.HasError() {
		return nil, diags
	}

	object, err := common.ToObject(value)
	if err != nil {
		diags.AddError("Unable to encode the alert channel credentials", err.Error())
		return nil, diags
	}

	if !withSecrets {
		for _, key := range secretKeys[plan.providerType()] {
			delete(object, key)
		}
	}

	return object, diags
}

// sendSecrets reports whether an update must send the write-only secrets:
// when secrets_wo_version changes, and when the channel switches between the
// Slack methods, where Rustrak does not carry the old method's token over.
func sendSecrets(plan, state resourceModel) bool {
	return !plan.SecretsWOVersion.Equal(state.SecretsWOVersion) || plan.kindAttribute() != state.kindAttribute()
}

func webhookFromPlan(ctx context.Context, url, template, secret types.String, headers types.Map) (webhookCredentials, diag.Diagnostics) {
	result := webhookCredentials{
		URL:      common.StringPointer(url),
		Template: common.StringPointer(template),
		Secret:   common.StringPointer(secret),
	}

	if headers.IsNull() || headers.IsUnknown() {
		return result, nil
	}

	values := map[string]string{}
	diags := headers.ElementsAs(ctx, &values, false)
	result.Headers = &values

	return result, diags
}

// readFrom copies an alert channel returned by the API into m. Secrets are
// never read back: Rustrak masks them, and write-only attributes stay null
// in state. Settings masked whole are not read either: m keeps the ones it
// has.
func (m *resourceModel) readFrom(channel *rustrakapi.AlertIntegration) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.Int64Value(int64(channel.Id))
	m.Name = types.StringValue(channel.Name)
	m.Enabled = types.BoolValue(channel.IsEnabled)

	if masked(channel.ProviderType, channel.Credentials) {
		return m.keepMaskedSettings(channel.Id)
	}

	if err := m.readCredentials(channel.ProviderType, channel.Credentials); err != nil {
		diags.AddError("Unable to read the alert channel credentials", err.Error())
	}

	return diags
}

// keepMaskedSettings keeps the settings m already has, which is all a
// channel's masked settings allow. An import has none to keep.
func (m *resourceModel) keepMaskedSettings(id int32) diag.Diagnostics {
	var diags diag.Diagnostics

	if m.providerType() == "" {
		diags.AddError("Unable to read the alert channel settings",
			fmt.Sprintf("Rustrak masks the settings of channel %d for a token without integrations:update. "+
				"Import the channel with a token that holds it.", id))

		return diags
	}

	diags.AddWarning("Alert channel settings not checked",
		fmt.Sprintf("Rustrak masks the settings of channel %d for a token without integrations:update, so "+
			"changes made to them outside Terraform are not detected.", id))

	return diags
}

// masked reports whether Rustrak masked a channel's settings whole, as it
// does for a token without integrations:update: then every string is the
// mask, not only the secrets. Only settings that are not secrets tell, and
// all of them must be the mask: a free-text setting such as a Slack
// username may hold "****" on its own. A webhook without a URL has no such
// setting, and nothing to read either.
func masked(providerType rustrakapi.ProviderType, credentials map[string]any) bool {
	settings := 0

	for key, value := range credentials {
		text, isString := value.(string)
		if !isString || slices.Contains(secretKeys[providerType], key) {
			continue
		}

		if text != secretMask {
			return false
		}

		settings++
	}

	return settings > 0
}

func (m *resourceModel) readCredentials(providerType rustrakapi.ProviderType, object map[string]any) error {
	m.Webhook, m.CustomWebhook, m.Email, m.SlackWebhook, m.SlackBot = nil, nil, nil, nil, nil

	switch providerType {
	case rustrakapi.ProviderTypeWebhook:
		var value webhookCredentials
		if err := common.FromObject(object, &value); err != nil {
			return err
		}

		m.Webhook = &webhookModel{
			URL:       types.StringPointerValue(value.URL),
			SecretWO:  types.StringNull(),
			HeadersWO: types.MapNull(types.StringType),
		}

	case rustrakapi.ProviderTypeCustomWebhook:
		var value webhookCredentials
		if err := common.FromObject(object, &value); err != nil {
			return err
		}

		m.CustomWebhook = &customWebhookModel{
			URL:       types.StringPointerValue(value.URL),
			Template:  types.StringPointerValue(value.Template),
			SecretWO:  types.StringNull(),
			HeadersWO: types.MapNull(types.StringType),
		}

	case rustrakapi.ProviderTypeEmail:
		var value emailCredentials
		if err := common.FromObject(object, &value); err != nil {
			return err
		}

		m.Email = &emailModel{
			SMTPHost:       types.StringPointerValue(value.SMTPHost),
			SMTPPort:       types.Int64PointerValue(value.SMTPPort),
			SMTPUsername:   types.StringPointerValue(value.SMTPUsername),
			SMTPPasswordWO: types.StringNull(),
			FromAddress:    types.StringPointerValue(value.FromAddress),
		}

	case rustrakapi.ProviderTypeSlack:
		return m.readSlack(object)

	default:
		return fmt.Errorf("unsupported provider type %q", providerType)
	}

	return nil
}

func (m *resourceModel) readSlack(object map[string]any) error {
	var value slackCredentials
	if err := common.FromObject(object, &value); err != nil {
		return err
	}

	if value.Method == slackMethodWebhook {
		m.SlackWebhook = &slackWebhookModel{WebhookURL: types.StringPointerValue(value.WebhookURL)}
		return nil
	}

	m.SlackBot = &slackBotModel{
		TokenWO:   types.StringNull(),
		Channel:   types.StringPointerValue(value.Channel),
		Username:  types.StringPointerValue(value.Username),
		IconEmoji: types.StringPointerValue(value.IconEmoji),
	}

	return nil
}
