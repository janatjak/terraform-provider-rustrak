// SPDX-License-Identifier: MPL-2.0

package alertchannel

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ resource.Resource                     = (*channelResource)(nil)
	_ resource.ResourceWithConfigure        = (*channelResource)(nil)
	_ resource.ResourceWithConfigValidators = (*channelResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*channelResource)(nil)
	_ resource.ResourceWithImportState      = (*channelResource)(nil)
	_ resource.ResourceWithIdentity         = (*channelResource)(nil)
)

var (
	httpURL         = regexp.MustCompile(`^https?://\S+$`)
	slackWebhookURL = regexp.MustCompile(`^https://hooks\.slack\.com/\S+$`)
)

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak alert channel"

// NewResource returns the rustrak_alert_channel resource.
func NewResource() resource.Resource {
	return &channelResource{}
}

type channelResource struct {
	client *client.Client
}

func (r *channelResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_alert_channel"
}

func (r *channelResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An alert channel says how Rustrak delivers alerts: a webhook, a webhook with a custom " +
			"body, email or Slack. Channels belong to the whole instance; alert rules of each project pick the " +
			"channels they notify. Managing channels needs the `integrations` permissions.\n\n" +
			"Secrets are [write-only attributes](https://opentofu.org/docs/language/ephemerality/write-only-attributes/): " +
			"they are never stored in state and the provider never reads them back. They are sent when the channel " +
			"is created and whenever `secrets_wo_version` changes; any other update leaves the stored secrets as " +
			"they are. To rotate a secret, change it and `secrets_wo_version`; to remove one, delete it from the " +
			"configuration and change `secrets_wo_version`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric channel ID, referenced by alert rules.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name, unique among the instance's channels.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether alerts go out through this channel. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"webhook":        webhookSchema(),
			"custom_webhook": customWebhookSchema(),
			"email":          emailSchema(),
			"slack_webhook":  slackWebhookSchema(),
			"slack_bot":      slackBotSchema(),
			"secrets_wo_version": schema.Int64Attribute{
				MarkdownDescription: "Change this number to send the write-only secrets: after rotating one, or to " +
					"remove one deleted from the configuration. Other updates leave the stored secrets as they are.",
				Optional: true,
			},
		},
	}
}

func webhookSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Deliver Rustrak's JSON alert payload with an HTTP POST.",
		Optional:            true,
		Attributes: map[string]schema.Attribute{
			"url":        urlAttribute("Target URL. May be left out when every alert rule sets its own URL."),
			"secret_wo":  secretAttribute("Write-only. Key Rustrak signs each request with."),
			"headers_wo": headersAttribute(),
		},
	}
}

func customWebhookSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Deliver a request body rendered from a [Minijinja](https://docs.rs/minijinja) template " +
			"over the alert payload. The rendered body must be valid JSON.",
		Optional: true,
		Attributes: map[string]schema.Attribute{
			"url": urlAttribute("Target URL. May be left out when every alert rule sets its own URL."),
			"template": schema.StringAttribute{
				MarkdownDescription: "Body template. Rustrak renders it with sample alerts when saving and rejects it " +
					"unless the result is valid JSON.",
				Required:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"secret_wo":  secretAttribute("Write-only. Key Rustrak signs each request with."),
			"headers_wo": headersAttribute(),
		},
	}
}

func emailSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Deliver alerts by email. Leave the SMTP settings out to use the instance's `SMTP_*` " +
			"settings; the recipients are set per alert rule.",
		Optional: true,
		Attributes: map[string]schema.Attribute{
			"smtp_host": schema.StringAttribute{
				MarkdownDescription: "SMTP server. Required unless the instance has a global SMTP server.",
				Optional:            true,
			},
			"smtp_port": schema.Int64Attribute{
				MarkdownDescription: "SMTP port.",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.Between(1, 65535)},
			},
			"smtp_username": schema.StringAttribute{
				MarkdownDescription: "SMTP user name.",
				Optional:            true,
			},
			"smtp_password_wo": secretAttribute("Write-only. SMTP password."),
			"from_address": schema.StringAttribute{
				MarkdownDescription: "Sender address.",
				Optional:            true,
			},
		},
	}
}

func slackWebhookSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Deliver alerts to Slack through an incoming webhook.",
		Optional:            true,
		Attributes: map[string]schema.Attribute{
			"webhook_url": schema.StringAttribute{
				MarkdownDescription: "Incoming webhook URL on `https://hooks.slack.com/`.",
				Required:            true,
				Sensitive:           true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(slackWebhookURL, "must be an https://hooks.slack.com/ URL"),
				},
			},
		},
	}
}

func slackBotSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Deliver alerts to Slack with a bot token (`chat.postMessage`).",
		Optional:            true,
		Attributes: map[string]schema.Attribute{
			"token_wo": schema.StringAttribute{
				MarkdownDescription: "Write-only. Bot token (`xoxb-…`). Sent on create, when `secrets_wo_version` " +
					"changes and when the channel switches from `slack_webhook`.",
				Required:   true,
				WriteOnly:  true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"channel": schema.StringAttribute{
				MarkdownDescription: "Default channel; alert rules can override it.",
				Optional:            true,
			},
			"username": schema.StringAttribute{
				MarkdownDescription: "Name the bot posts as.",
				Optional:            true,
			},
			"icon_emoji": schema.StringAttribute{
				MarkdownDescription: "Emoji the bot posts with, such as `:rotating_light:`.",
				Optional:            true,
			},
		},
	}
}

func urlAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description,
		Optional:            true,
		Validators: []validator.String{
			stringvalidator.RegexMatches(httpURL, "must be an http:// or https:// URL"),
		},
	}
}

func secretAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description + " Not stored in state; sent on create and when `secrets_wo_version` changes.",
		Optional:            true,
		WriteOnly:           true,
	}
}

func headersAttribute() schema.MapAttribute {
	return schema.MapAttribute{
		MarkdownDescription: "Write-only. Extra request headers, usually carrying tokens. Not stored in state; " +
			"sent on create and when `secrets_wo_version` changes.",
		ElementType: types.StringType,
		Optional:    true,
		WriteOnly:   true,
	}
}

func (r *channelResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(
			path.MatchRoot("webhook"),
			path.MatchRoot("custom_webhook"),
			path.MatchRoot("email"),
			path.MatchRoot("slack_webhook"),
			path.MatchRoot("slack_bot"),
		),
	}
}

func (r *channelResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = common.IDIdentitySchema("Numeric alert channel ID.")
}

func (r *channelResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

// ModifyPlan replaces the channel when its provider type changes: Rustrak
// cannot change the type of an existing channel. Switching between the two
// Slack methods stays an in-place update.
func (r *channelResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}

	var state, plan resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	if state.providerType() != "" && state.providerType() != plan.providerType() {
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root(plan.kindAttribute()))
	}
}

func (r *channelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	plan, config, ok := planAndConfig(ctx, req.Plan, req.Config, &resp.Diagnostics)
	if !ok {
		return
	}

	creds, diags := credentials(ctx, plan, config, true)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	channel, err := r.client.CreateAlertChannel(ctx, rustrakapi.CreateAlertIntegration{
		Name:         plan.Name.ValueString(),
		ProviderType: plan.providerType(),
		IsEnabled:    plan.Enabled.ValueBoolPointer(),
		Credentials:  creds,
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+errorSummary, describe(err))
		return
	}

	resp.Diagnostics.Append(plan.readFrom(channel)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: plan.ID})...)
}

func (r *channelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	id, ok := common.StateID(state.ID, &resp.Diagnostics)
	if !ok {
		return
	}

	channel, err := r.client.GetAlertChannel(ctx, id)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}

	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, err.Error())
		return
	}

	// Imported channels have no enabled value in state yet.
	if state.Enabled.IsNull() {
		state.Enabled = types.BoolValue(channel.IsEnabled)
	}

	resp.Diagnostics.Append(state.readFrom(channel)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: state.ID})...)
}

func (r *channelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	plan, config, ok := planAndConfig(ctx, req.Plan, req.Config, &resp.Diagnostics)
	if !ok {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	id, ok := common.StateID(plan.ID, &resp.Diagnostics)
	if !ok {
		return
	}

	creds, diags := credentials(ctx, plan, config, sendSecrets(plan, state))
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	channel, err := r.client.UpdateAlertChannel(ctx, id, rustrakapi.UpdateAlertIntegration{
		Name:        nullable.NewNullableWithValue(plan.Name.ValueString()),
		IsEnabled:   nullable.NewNullableWithValue(plan.Enabled.ValueBool()),
		Credentials: nullable.NewNullableWithValue(creds),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to update "+errorSummary, describe(err))
		return
	}

	resp.Diagnostics.Append(plan.readFrom(channel)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: plan.ID})...)
}

func (r *channelResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	id, ok := common.StateID(state.ID, &resp.Diagnostics)
	if !ok {
		return
	}

	if err := r.client.DeleteAlertChannel(ctx, id); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete "+errorSummary, err.Error())
	}
}

// ImportState accepts the numeric channel ID, either as the import ID or
// through the resource identity. Secrets cannot be imported.
func (r *channelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	common.ImportByID(ctx, "an alert channel", req, resp)
}

// planAndConfig reads the plan and, for the write-only secrets that a plan
// never holds, the configuration.
func planAndConfig(ctx context.Context, plan, config common.Reader, diags *diag.Diagnostics) (resourceModel, resourceModel, bool) {
	var planned, configured resourceModel

	if !common.Append(diags, plan.Get(ctx, &planned)) {
		return planned, configured, false
	}

	if !common.Append(diags, config.Get(ctx, &configured)) {
		return planned, configured, false
	}

	return planned, configured, true
}

// describe turns an API error into a diagnostic detail, with a hint for the
// errors users can fix themselves.
func describe(err error) string {
	if client.IsConflict(err) {
		return err.Error() + "\n\nChannel names are unique. Another alert channel already uses this `name`."
	}

	return err.Error()
}
