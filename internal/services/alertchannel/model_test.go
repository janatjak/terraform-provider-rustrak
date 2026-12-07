// SPDX-License-Identifier: MPL-2.0

package alertchannel

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func TestCredentialsTakeSecretsFromConfig(t *testing.T) {
	t.Parallel()

	headers := types.MapValueMust(types.StringType, map[string]attr.Value{
		"Authorization": types.StringValue("Bearer abc"),
	})

	tests := map[string]struct {
		plan   resourceModel
		config resourceModel
		want   string
	}{
		"webhook with secrets": {
			plan: resourceModel{Webhook: &webhookModel{
				URL: types.StringValue("https://example.com/hook"), SecretWO: types.StringNull(), HeadersWO: types.MapNull(types.StringType),
			}},
			config: resourceModel{Webhook: &webhookModel{
				URL: types.StringValue("https://example.com/hook"), SecretWO: types.StringValue("s3cret"), HeadersWO: headers,
			}},
			want: `{"headers":{"Authorization":"Bearer abc"},"secret":"s3cret","url":"https://example.com/hook"}`,
		},
		"webhook without secrets clears them": {
			plan: resourceModel{Webhook: &webhookModel{
				URL: types.StringNull(), SecretWO: types.StringNull(), HeadersWO: types.MapNull(types.StringType),
			}},
			config: resourceModel{Webhook: &webhookModel{
				URL: types.StringNull(), SecretWO: types.StringNull(), HeadersWO: types.MapNull(types.StringType),
			}},
			want: `{"headers":null,"secret":null}`,
		},
		"email": {
			plan: resourceModel{Email: &emailModel{
				SMTPHost: types.StringValue("smtp.example.com"), SMTPPort: types.Int64Value(587),
				SMTPUsername: types.StringNull(), SMTPPasswordWO: types.StringNull(), FromAddress: types.StringNull(),
			}},
			config: resourceModel{Email: &emailModel{SMTPPasswordWO: types.StringValue("pw")}},
			want:   `{"smtp_host":"smtp.example.com","smtp_password":"pw","smtp_port":587}`,
		},
		"slack bot": {
			plan: resourceModel{SlackBot: &slackBotModel{
				TokenWO: types.StringNull(), Channel: types.StringValue("#ops"), Username: types.StringNull(), IconEmoji: types.StringNull(),
			}},
			config: resourceModel{SlackBot: &slackBotModel{TokenWO: types.StringValue("xoxb-1")}},
			want:   `{"channel":"#ops","method":"bot_token","token":"xoxb-1"}`,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			object, diags := credentials(context.Background(), tc.plan, tc.config, true)
			if diags.HasError() {
				t.Fatal(diags)
			}

			got, _ := json.Marshal(object)
			if string(got) != tc.want {
				t.Errorf("credentials() = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestCredentialsWithoutSecretsLeaveThemOut(t *testing.T) {
	t.Parallel()

	model := resourceModel{Webhook: &webhookModel{
		URL: types.StringValue("https://example.com/hook"), SecretWO: types.StringValue("s3cret"), HeadersWO: types.MapNull(types.StringType),
	}}

	object, diags := credentials(context.Background(), model, model, false)
	if diags.HasError() {
		t.Fatal(diags)
	}

	got, _ := json.Marshal(object)
	if want := `{"url":"https://example.com/hook"}`; string(got) != want {
		t.Errorf("credentials() = %s, want %s: Rustrak keeps secrets an update leaves out", got, want)
	}
}

func TestSendSecrets(t *testing.T) {
	t.Parallel()

	webhook := resourceModel{Webhook: &webhookModel{}, SecretsWOVersion: types.Int64Value(1)}
	slackWebhook := resourceModel{SlackWebhook: &slackWebhookModel{}, SecretsWOVersion: types.Int64Null()}
	slackBot := resourceModel{SlackBot: &slackBotModel{}, SecretsWOVersion: types.Int64Null()}

	tests := map[string]struct {
		plan, state resourceModel
		want        bool
	}{
		"same version":                   {webhook, webhook, false},
		"new version":                    {resourceModel{Webhook: &webhookModel{}, SecretsWOVersion: types.Int64Value(2)}, webhook, true},
		"first version after an import":  {webhook, resourceModel{Webhook: &webhookModel{}, SecretsWOVersion: types.Int64Null()}, true},
		"slack webhook to bot":           {slackBot, slackWebhook, true},
		"slack bot with the same method": {slackBot, slackBot, false},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := sendSecrets(tc.plan, tc.state); got != tc.want {
				t.Errorf("sendSecrets() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestReadFromNeverStoresSecrets(t *testing.T) {
	t.Parallel()

	channel := &rustrakapi.AlertIntegration{
		Id:           3,
		Name:         "ops",
		IsEnabled:    true,
		ProviderType: rustrakapi.ProviderTypeSlack,
		Credentials:  map[string]any{"method": "bot_token", "token": "****", "channel": "#ops"},
	}

	var model resourceModel
	if diags := model.readFrom(channel); diags.HasError() {
		t.Fatal(diags)
	}

	if model.SlackBot == nil || model.SlackWebhook != nil {
		t.Fatalf("a bot_token channel must read as slack_bot, got %+v", model)
	}

	if !model.SlackBot.TokenWO.IsNull() {
		t.Error("the write-only token must stay null in state")
	}

	if model.SlackBot.Channel.ValueString() != "#ops" {
		t.Errorf("channel = %q, want #ops", model.SlackBot.Channel.ValueString())
	}
}

func TestMasked(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name         string
		providerType rustrakapi.ProviderType
		credentials  map[string]any
		want         bool
	}{
		{
			name:         "webhook seen with integrations:update",
			providerType: rustrakapi.ProviderTypeWebhook,
			credentials:  map[string]any{"url": "https://example.com/hook", "secret": "****"},
		},
		{
			name:         "webhook masked whole",
			providerType: rustrakapi.ProviderTypeWebhook,
			credentials:  map[string]any{"url": "****", "secret": "****"},
			want:         true,
		},
		{
			name:         "webhook without a URL has only secrets",
			providerType: rustrakapi.ProviderTypeWebhook,
			credentials:  map[string]any{"secret": "****", "headers": map[string]any{"Authorization": "****"}},
		},
		{
			name:         "Slack method masked",
			providerType: rustrakapi.ProviderTypeSlack,
			credentials:  map[string]any{"method": "****", "webhook_url": "****"},
			want:         true,
		},
		{
			name:         "Slack bot whose username is the mask itself",
			providerType: rustrakapi.ProviderTypeSlack,
			credentials:  map[string]any{"method": "bot_token", "token": "****", "channel": "#ops", "username": "****"},
		},
		{
			name:         "email masked whole",
			providerType: rustrakapi.ProviderTypeEmail,
			credentials: map[string]any{
				"smtp_host": "****", "smtp_port": float64(587), "smtp_username": "****",
				"smtp_password": "****", "from_address": "****",
			},
			want: true,
		},
		{
			name:         "email with only a port and a password",
			providerType: rustrakapi.ProviderTypeEmail,
			credentials:  map[string]any{"smtp_port": float64(587), "smtp_password": "****"},
		},
		{
			name:         "email with no settings",
			providerType: rustrakapi.ProviderTypeEmail,
			credentials:  map[string]any{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := masked(tc.providerType, tc.credentials); got != tc.want {
				t.Errorf("masked() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestReadFromKeepsMaskedSettings(t *testing.T) {
	t.Parallel()

	model := resourceModel{SlackWebhook: &slackWebhookModel{WebhookURL: types.StringValue("https://hooks.slack.com/services/T/B/X")}}
	channel := &rustrakapi.AlertIntegration{
		Id:           3,
		Name:         "ops",
		ProviderType: rustrakapi.ProviderTypeSlack,
		Credentials:  map[string]any{"method": "****", "webhook_url": "****"},
	}

	diags := model.readFrom(channel)
	if diags.HasError() {
		t.Fatal(diags)
	}

	if diags.WarningsCount() != 1 {
		t.Errorf("want a warning that the settings are not checked, got %v", diags)
	}

	if model.SlackWebhook == nil || model.SlackBot != nil {
		t.Fatalf("a masked method must not turn the webhook into a bot, got %+v", model)
	}

	if model.SlackWebhook.WebhookURL.ValueString() != "https://hooks.slack.com/services/T/B/X" {
		t.Errorf("webhook_url = %s, want the one in state", model.SlackWebhook.WebhookURL)
	}
}

func TestReadFromMaskedSettingsOnImport(t *testing.T) {
	t.Parallel()

	var model resourceModel

	channel := &rustrakapi.AlertIntegration{
		Id:           3,
		Name:         "ops",
		ProviderType: rustrakapi.ProviderTypeWebhook,
		Credentials:  map[string]any{"url": "****"},
	}

	if diags := model.readFrom(channel); !diags.HasError() {
		t.Error("an import of masked settings must fail instead of leaving the channel kind unset")
	}
}

func TestReadFromEmailWithoutSettings(t *testing.T) {
	t.Parallel()

	var model resourceModel

	channel := &rustrakapi.AlertIntegration{Id: 3, Name: "mail", ProviderType: rustrakapi.ProviderTypeEmail, Credentials: map[string]any{}}

	if diags := model.readFrom(channel); diags.HasError() {
		t.Fatal(diags)
	}

	if model.Email == nil || !model.Email.SMTPHost.IsNull() {
		t.Errorf("an email channel without settings must read as an empty email block, got %+v", model.Email)
	}
}
