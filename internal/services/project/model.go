// SPDX-License-Identifier: MPL-2.0

// Package project implements the rustrak_project resource and data source.
package project

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// projectAttributes are the attributes the resource and the data source share.
type projectAttributes struct {
	ID                         types.Int64          `tfsdk:"id"`
	Name                       types.String         `tfsdk:"name"`
	Slug                       types.String         `tfsdk:"slug"`
	Platform                   types.String         `tfsdk:"platform"`
	RateLimitPerMinute         types.Int64          `tfsdk:"rate_limit_per_minute"`
	RateLimitPerHour           types.Int64          `tfsdk:"rate_limit_per_hour"`
	ResolveAgeHours            types.Int64          `tfsdk:"resolve_age_hours"`
	DisabledProducts           types.Set            `tfsdk:"disabled_products"`
	ScrubIPAddresses           types.Bool           `tfsdk:"scrub_ip_addresses"`
	ScrubData                  types.Bool           `tfsdk:"scrub_data"`
	ScrubDefaults              types.Bool           `tfsdk:"scrub_defaults"`
	SensitiveFields            types.Set            `tfsdk:"sensitive_fields"`
	SafeFields                 types.Set            `tfsdk:"safe_fields"`
	RelayPIIConfig             jsontypes.Normalized `tfsdk:"relay_pii_config"`
	ReplayRageClickIssues      types.Bool           `tfsdk:"replay_rage_click_issues"`
	ReplayHydrationErrorIssues types.Bool           `tfsdk:"replay_hydration_error_issues"`
	DSN                        types.String         `tfsdk:"dsn"`
	SentryKey                  types.String         `tfsdk:"sentry_key"`
}

// resourceModel is the state of a rustrak_project resource.
type resourceModel struct {
	projectAttributes

	ForwardDSN         types.String `tfsdk:"forward_dsn"`
	ForwardEnabled     types.Bool   `tfsdk:"forward_enabled"`
	DeletionProtection types.Bool   `tfsdk:"deletion_protection"`
}

// newProjectForwarding is what a new project forwards: nothing, with
// forwarding switched on for when a DSN is set.
var newProjectForwarding = resourceModel{ForwardDSN: types.StringNull(), ForwardEnabled: types.BoolValue(true)}

// readForwarding copies the Sentry forwarding settings into m. Without
// client-keys:read Rustrak returns no DSN, the project's own or the one it
// forwards to; m then keeps the one it has.
func (m *resourceModel) readForwarding(project *rustrakapi.ProjectResponse) {
	m.ForwardEnabled = types.BoolValue(project.ForwardEnabled)

	if !project.SentryKey.IsSpecified() || project.SentryKey.IsNull() {
		return
	}

	m.ForwardDSN = common.StringFromNullable(project.ForwardDsn)
}

// addForwarding adds to body the forwarding settings that differ between
// plan and prior, and reports whether there were any. Rustrak refuses a
// request that names them at all, even as null, without client-keys:read,
// so they are sent only when they change.
func addForwarding(body *rustrakapi.UpdateProject, plan, prior resourceModel) bool {
	changed := false

	if !plan.ForwardDSN.Equal(prior.ForwardDSN) {
		body.ForwardDsn = nullableString(plan.ForwardDSN)
		changed = true
	}

	if !plan.ForwardEnabled.Equal(prior.ForwardEnabled) {
		body.ForwardEnabled = nullable.NewNullableWithValue(plan.ForwardEnabled.ValueBool())
		changed = true
	}

	return changed
}

// nullableString is value, or an explicit null that clears it.
func nullableString(value types.String) nullable.Nullable[string] {
	if value.IsNull() {
		return nullable.NewNullNullable[string]()
	}

	return nullable.NewNullableWithValue(value.ValueString())
}

// readFrom copies a project returned by the API into a.
func (a *projectAttributes) readFrom(ctx context.Context, project *rustrakapi.ProjectResponse) diag.Diagnostics {
	a.ID = types.Int64Value(int64(project.Id))
	a.Name = types.StringValue(project.Name)
	a.Slug = types.StringValue(project.Slug)
	a.Platform = common.StringFromNullable(project.Platform)
	a.RateLimitPerMinute = common.Int64FromNullable(project.RateLimitPerMinute)
	a.RateLimitPerHour = common.Int64FromNullable(project.RateLimitPerHour)
	a.ResolveAgeHours = common.Int64FromNullable(project.ResolveAge)
	a.ScrubIPAddresses = types.BoolValue(project.ScrubIpAddresses)
	a.ReplayRageClickIssues = types.BoolValue(project.ReplayRageClickIssues)
	a.ReplayHydrationErrorIssues = types.BoolValue(project.ReplayHydrationErrorIssues)
	a.DSN = common.StringFromNullable(project.Dsn)
	a.SentryKey = common.StringFromNullable(project.SentryKey)

	products := make([]string, 0, len(project.DisabledProducts))
	for _, product := range project.DisabledProducts {
		products = append(products, string(product))
	}

	disabled, diags := types.SetValueFrom(ctx, types.StringType, products)
	a.DisabledProducts = disabled

	diags.Append(a.readScrubbing(ctx, project)...)

	return diags
}

// createRequest holds what Rustrak accepts when creating a project.
func createRequest(plan resourceModel) rustrakapi.CreateProject {
	return rustrakapi.CreateProject{
		Name:     plan.Name.ValueString(),
		Slug:     common.OptionalString(plan.Slug),
		Platform: common.OptionalString(plan.Platform),
	}
}

// settingsRequest holds the settings Rustrak accepts only on update. It
// reports false when the plan leaves all of them at their defaults, so a
// freshly created project needs no follow-up request. The replay issues and
// the data scrubbers default to on, the other flags to off.
func settingsRequest(ctx context.Context, plan resourceModel) (rustrakapi.UpdateProject, bool, diag.Diagnostics) {
	products, diags := disabledProducts(ctx, plan.DisabledProducts)
	if diags.HasError() {
		return rustrakapi.UpdateProject{}, false, diags
	}

	needed := !plan.RateLimitPerMinute.IsNull() ||
		!plan.RateLimitPerHour.IsNull() ||
		!plan.ResolveAgeHours.IsNull() ||
		plan.ScrubIPAddresses.ValueBool() ||
		!plan.ReplayRageClickIssues.ValueBool() ||
		!plan.ReplayHydrationErrorIssues.ValueBool() ||
		len(products) > 0

	body := rustrakapi.UpdateProject{
		RateLimitPerMinute:         common.NullableInt64(plan.RateLimitPerMinute),
		RateLimitPerHour:           common.NullableInt64(plan.RateLimitPerHour),
		ResolveAge:                 common.NullableInt64(plan.ResolveAgeHours),
		DisabledProducts:           nullable.NewNullableWithValue(products),
		ScrubIpAddresses:           nullable.NewNullableWithValue(plan.ScrubIPAddresses.ValueBool()),
		ReplayRageClickIssues:      nullable.NewNullableWithValue(plan.ReplayRageClickIssues.ValueBool()),
		ReplayHydrationErrorIssues: nullable.NewNullableWithValue(plan.ReplayHydrationErrorIssues.ValueBool()),
	}

	scrubbing, scrubbingDiags := addScrubbing(ctx, &body, plan.projectAttributes)
	diags.Append(scrubbingDiags...)

	return body, needed || scrubbing, diags
}

// updateRequest holds the full desired state of a project. Null optional
// settings are sent as null, which clears them; a null slug or platform is
// left out, because Rustrak cannot clear those. Sentry forwarding is sent
// only where it differs from state.
func updateRequest(ctx context.Context, plan, state resourceModel) (rustrakapi.UpdateProject, diag.Diagnostics) {
	body, _, diags := settingsRequest(ctx, plan)

	body.Name = nullable.NewNullableWithValue(plan.Name.ValueString())
	body.Slug = common.OptionalString(plan.Slug)
	body.Platform = common.OptionalString(plan.Platform)

	addForwarding(&body, plan, state)

	return body, diags
}

func disabledProducts(ctx context.Context, set types.Set) ([]rustrakapi.Product, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return []rustrakapi.Product{}, nil
	}

	var names []string

	diags := set.ElementsAs(ctx, &names, false)

	products := make([]rustrakapi.Product, 0, len(names))
	for _, name := range names {
		products = append(products, rustrakapi.Product(name))
	}

	return products, diags
}
