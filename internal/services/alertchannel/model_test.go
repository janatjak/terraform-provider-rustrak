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

func TestReadFromKeepsStateWithoutCredentials(t *testing.T) {
	t.Parallel()

	model := resourceModel{Email: &emailModel{SMTPHost: types.StringValue("smtp.example.com")}}
	channel := &rustrakapi.AlertIntegration{Id: 3, Name: "mail", ProviderType: rustrakapi.ProviderTypeEmail}

	if diags := model.readFrom(channel); diags.HasError() {
		t.Fatal(diags)
	}

	if model.Email == nil || model.Email.SMTPHost.ValueString() != "smtp.example.com" {
		t.Error("credentials the token cannot read must keep their state")
	}
}
