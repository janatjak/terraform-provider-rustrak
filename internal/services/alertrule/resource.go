// SPDX-License-Identifier: MPL-2.0

package alertrule

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ resource.Resource                 = (*ruleResource)(nil)
	_ resource.ResourceWithConfigure    = (*ruleResource)(nil)
	_ resource.ResourceWithImportState  = (*ruleResource)(nil)
	_ resource.ResourceWithIdentity     = (*ruleResource)(nil)
	_ resource.ResourceWithUpgradeState = (*ruleResource)(nil)
)

var (
	// alertTypes are the triggers a rule can name (models/alert.rs,
	// AlertType).
	alertTypes = []string{"new_issue", "regression", "new_feedback", "new_event", "escalating", "resolved"}
	levels     = []string{"debug", "info", "warning", "error", "fatal"}
	// issueTypes are the types an issue_type condition can name
	// (models/alert.rs, ISSUE_TYPES).
	issueTypes   = []string{"error", "uptime_domain_failure"}
	httpURL      = regexp.MustCompile(`^https?://\S+$`)
	emailAddress = regexp.MustCompile(`@`)
)

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak alert rule"

// NewResource returns the rustrak_alert_rule resource.
func NewResource() resource.Resource {
	return &ruleResource{}
}

type ruleResource struct {
	client *client.Client
}

func (r *ruleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_alert_rule"
}

func (r *ruleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// Version 1 replaced alert_type with alert_types (Rustrak 0.40).
		Version: 1,
		MarkdownDescription: "An alert rule says when a project notifies its alert channels: on a new issue, on a " +
			"regression (a resolved issue comes back), on new user feedback, when an issue is resolved and on " +
			"other triggers, optionally filtered by level, environment and event count.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric rule ID.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"project_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the project the rule belongs to. Changing it replaces the rule.",
				Required:            true,
				Validators:          []validator.Int64{common.IDValidator()},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"alert_types": schema.SetAttribute{
				MarkdownDescription: "What fires the rule, any of: `new_issue`, `regression` (a resolved issue comes " +
					"back), `new_feedback`, `new_event` (every event of an issue, new or not; set `cooldown_minutes` " +
					"to hear of an issue once in a while), `escalating` (an archived issue comes back: one archived " +
					"until it escalates gets more events than forecast, or one archived until a number of events or " +
					"users reaches it) or `resolved` (an issue is resolved, by hand or by Rustrak). An event that " +
					"meets several of them fires the rule once. Replaces `alert_type` of provider 0.2.0 and " +
					"earlier: write `alert_types = [\"new_issue\"]` for `alert_type = \"new_issue\"`.",
				ElementType: types.StringType,
				Required:    true,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(alertTypes...)),
				},
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the rule fires. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"min_level": schema.StringAttribute{
				MarkdownDescription: "Quietest event level that still fires: `debug`, `info`, `warning`, `error` or " +
					"`fatal`. Not set means every level. A resolution has no level, so with `min_level` set the " +
					"`resolved` trigger never fires.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf(levels...), levelIgnoresResolutions{}},
			},
			"environments": schema.SetAttribute{
				MarkdownDescription: "Only events from these environments fire. Empty (the default) means every " +
					"environment. A resolution has the environment of its issue only when the issue was seen in one " +
					"environment, so with environments listed it fires only for such issues.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
			},
			"min_events": schema.Int64Attribute{
				MarkdownDescription: "For the `new_issue` trigger: fire on the event that brings a new issue to this " +
					"count instead of on its first event. The other triggers do not count events.",
				Optional:   true,
				Validators: []validator.Int64{int64validator.AtLeast(1)},
			},
			"issue_type": schema.SingleNestedAttribute{
				MarkdownDescription: "Fire only for issues of one type, or for every type but one. Not set fires for " +
					"every type.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"value": schema.StringAttribute{
						MarkdownDescription: "Issue type: `error` or `uptime_domain_failure` (an uptime monitor " +
							"that stopped answering).",
						Required:   true,
						Validators: []validator.String{stringvalidator.OneOf(issueTypes...)},
					},
					"include": schema.BoolAttribute{
						MarkdownDescription: "`true` (the default) fires only for this type; `false` fires for every " +
							"other type.",
						Optional: true,
						Computed: true,
						Default:  booldefault.StaticBool(true),
					},
				},
			},
			"cooldown_minutes": schema.Int64Attribute{
				MarkdownDescription: "After firing for an issue, stay quiet for the same issue this many minutes. " +
					"Defaults to `0`.",
				Optional:   true,
				Computed:   true,
				Default:    int64default.StaticInt64(0),
				Validators: []validator.Int64{int64validator.Between(0, common.MaxInt32)},
			},
			"channels": channelsSchema(),
		},
	}
}

func channelsSchema() schema.SetNestedAttribute {
	return schema.SetNestedAttribute{
		MarkdownDescription: "Alert channels the rule notifies. Each entry can override the channel's routing for " +
			"this rule; set the routing that matches the channel's type. Defaults to none.",
		Optional:   true,
		Computed:   true,
		Default:    setdefault.StaticValue(types.SetValueMust(channelObjectType(), []attr.Value{})),
		Validators: []validator.Set{uniqueChannels{}},
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"channel_id": schema.Int64Attribute{
					MarkdownDescription: "ID of a `rustrak_alert_channel`.",
					Required:            true,
					Validators:          []validator.Int64{common.IDValidator()},
				},
				"email": schema.SingleNestedAttribute{
					MarkdownDescription: "Routing for an email channel. Required for email channels.",
					Optional:            true,
					Validators:          []validator.Object{conflictsWithSiblings("slack", "webhook")},
					Attributes: map[string]schema.Attribute{
						"recipients": schema.SetAttribute{
							MarkdownDescription: "Email addresses to send the alert to.",
							ElementType:         types.StringType,
							Required:            true,
							Validators: []validator.Set{
								setvalidator.SizeAtLeast(1),
								setvalidator.ValueStringsAre(stringvalidator.RegexMatches(emailAddress, "must be an email address")),
							},
						},
					},
				},
				"slack": schema.SingleNestedAttribute{
					MarkdownDescription: "Routing for a Slack bot channel. A channel is required here unless the " +
						"alert channel has a default one.",
					Optional:   true,
					Validators: []validator.Object{conflictsWithSiblings("webhook")},
					Attributes: map[string]schema.Attribute{
						"channel": schema.StringAttribute{
							MarkdownDescription: "Slack channel, such as `#api-alerts`.",
							Optional:            true,
							Validators: []validator.String{
								stringvalidator.AtLeastOneOf(siblings("username", "icon_emoji")...),
							},
						},
						"username": schema.StringAttribute{
							MarkdownDescription: "Name the bot posts as.",
							Optional:            true,
						},
						"icon_emoji": schema.StringAttribute{
							MarkdownDescription: "Emoji the bot posts with.",
							Optional:            true,
						},
					},
				},
				"webhook": schema.SingleNestedAttribute{
					MarkdownDescription: "Routing for a webhook or custom webhook channel. A URL other than the " +
						"channel's own needs the `integrations:update` permission.",
					Optional: true,
					Attributes: map[string]schema.Attribute{
						"url": schema.StringAttribute{
							MarkdownDescription: "URL to call instead of the channel's.",
							Optional:            true,
							Validators: []validator.String{
								stringvalidator.RegexMatches(httpURL, "must be an http:// or https:// URL"),
								stringvalidator.AtLeastOneOf(siblings("extra_headers")...),
							},
						},
						"extra_headers": schema.MapAttribute{
							MarkdownDescription: "Headers added to the channel's own. Rustrak returns them as " +
								"they are, so they are kept in state, marked sensitive.",
							ElementType: types.StringType,
							Optional:    true,
							Sensitive:   true,
							Validators:  []validator.Map{mapvalidator.SizeAtLeast(1)},
						},
					},
				},
			},
		},
	}
}

// channelObjectType is the type of one entry of channels.
func channelObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"channel_id": types.Int64Type,
		"email": types.ObjectType{AttrTypes: map[string]attr.Type{
			"recipients": types.SetType{ElemType: types.StringType},
		}},
		"slack": types.ObjectType{AttrTypes: map[string]attr.Type{
			"channel":    types.StringType,
			"username":   types.StringType,
			"icon_emoji": types.StringType,
		}},
		"webhook": types.ObjectType{AttrTypes: map[string]attr.Type{
			"url":           types.StringType,
			"extra_headers": types.MapType{ElemType: types.StringType},
		}},
	}}
}

func siblings(names ...string) []path.Expression {
	expressions := make([]path.Expression, 0, len(names))
	for _, name := range names {
		expressions = append(expressions, path.MatchRelative().AtParent().AtName(name))
	}

	return expressions
}

func conflictsWithSiblings(names ...string) validator.Object {
	return objectvalidator.ConflictsWith(siblings(names...)...)
}

func (r *ruleResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"project_id": identityschema.Int64Attribute{
				Description:       "ID of the project the rule belongs to.",
				RequiredForImport: true,
			},
			"id": identityschema.Int64Attribute{
				Description:       "Numeric rule ID.",
				RequiredForImport: true,
			},
		},
	}
}

func (r *ruleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *ruleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan resourceModel
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	projectID, ok := projectIDOf(plan, &resp.Diagnostics)
	if !ok {
		return
	}

	body, diags := createRequest(ctx, plan)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	rule, err := r.client.CreateAlertRule(ctx, projectID, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+errorSummary, err.Error())
		return
	}

	// Rustrak creates every rule enabled.
	if !plan.Enabled.ValueBool() {
		disabled, err := r.client.UpdateAlertRule(ctx, projectID, rule.Id, rustrakapi.UpdateAlertRule{
			IsEnabled: nullable.NewNullableWithValue(false),
		})
		if err != nil {
			r.rollbackCreate(ctx, projectID, rule.Id, &resp.Diagnostics)
			resp.Diagnostics.AddError("Unable to disable the new "+errorSummary, err.Error())

			return
		}

		rule = disabled
	}

	resp.Diagnostics.Append(plan.readFrom(rule)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identityOf(plan))...)
}

// rollbackCreate deletes a rule that could not be disabled, so a failed apply
// does not leave an enabled rule behind.
func (r *ruleResource) rollbackCreate(ctx context.Context, projectID, ruleID int32, diags *diag.Diagnostics) {
	if err := r.client.DeleteAlertRule(ctx, projectID, ruleID); err != nil && !client.IsNotFound(err) {
		diags.AddWarning("Unable to roll back the new "+errorSummary,
			fmt.Sprintf("Rule %d of project %d was created enabled and could not be deleted again; delete it manually: %s",
				ruleID, projectID, err))
	}
}

func (r *ruleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	projectID, ruleID, ok := idsOf(state, &resp.Diagnostics)
	if !ok {
		return
	}

	rule, err := r.client.GetAlertRule(ctx, projectID, ruleID)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}

	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, err.Error())
		return
	}

	resp.Diagnostics.Append(state.readFrom(rule)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identityOf(state))...)
}

func (r *ruleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan resourceModel
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	projectID, ruleID, ok := idsOf(plan, &resp.Diagnostics)
	if !ok {
		return
	}

	stored, err := r.client.GetAlertRule(ctx, projectID, ruleID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, err.Error())
		return
	}

	body, diags := updateRequest(ctx, plan, stored.Conditions)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	rule, err := r.client.UpdateAlertRule(ctx, projectID, ruleID, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update "+errorSummary, err.Error())
		return
	}

	resp.Diagnostics.Append(plan.readFrom(rule)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identityOf(plan))...)
}

func (r *ruleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	projectID, ruleID, ok := idsOf(state, &resp.Diagnostics)
	if !ok {
		return
	}

	if err := r.client.DeleteAlertRule(ctx, projectID, ruleID); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete "+errorSummary, err.Error())
	}
}

// ImportState accepts "<project_id>/<rule_id>" as the import ID, or the
// resource identity.
func (r *ruleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	identity, diags := importedIdentity(ctx, req)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), identity.ProjectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), identity.ID)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identity)...)
}

func importedIdentity(ctx context.Context, req resource.ImportStateRequest) (identityModel, diag.Diagnostics) {
	var (
		identity identityModel
		diags    diag.Diagnostics
	)

	if req.ID == "" {
		if req.Identity == nil {
			diags.AddError("Missing import ID", `Import a rule as "<project_id>/<rule_id>".`)
			return identity, diags
		}

		diags.Append(req.Identity.Get(ctx, &identity)...)

		return identity, diags
	}

	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 {
		diags.AddError("Invalid import ID", fmt.Sprintf(`Import a rule as "<project_id>/<rule_id>", got %q.`, req.ID))
		return identity, diags
	}

	projectID, projectErr := common.ParseID32(parts[0])
	ruleID, ruleErr := common.ParseID32(parts[1])

	if projectErr != nil || ruleErr != nil {
		diags.AddError("Invalid import ID", fmt.Sprintf(`Import a rule as "<project_id>/<rule_id>", got %q.`, req.ID))
		return identity, diags
	}

	identity.ProjectID = types.Int64Value(int64(projectID))
	identity.ID = types.Int64Value(int64(ruleID))

	return identity, diags
}

func identityOf(model resourceModel) identityModel {
	return identityModel{ProjectID: model.ProjectID, ID: model.ID}
}

func projectIDOf(model resourceModel, diags *diag.Diagnostics) (int32, bool) {
	id, err := common.ID32(model.ProjectID)
	if err != nil {
		diags.AddAttributeError(path.Root("project_id"), "Invalid project ID", err.Error())
		return 0, false
	}

	return id, true
}

// idsOf returns the project and rule IDs from plan or state.
func idsOf(model resourceModel, diags *diag.Diagnostics) (int32, int32, bool) {
	projectID, ok := projectIDOf(model, diags)
	if !ok {
		return 0, 0, false
	}

	ruleID, ok := common.StateID(model.ID, diags)

	return projectID, ruleID, ok
}
