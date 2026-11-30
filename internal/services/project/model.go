// SPDX-License-Identifier: MPL-2.0

// Package project implements the rustrak_project resource and data source.
package project

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// projectAttributes are the attributes the resource and the data source share.
type projectAttributes struct {
	ID                 types.Int64  `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	Slug               types.String `tfsdk:"slug"`
	Platform           types.String `tfsdk:"platform"`
	RateLimitPerMinute types.Int64  `tfsdk:"rate_limit_per_minute"`
	RateLimitPerHour   types.Int64  `tfsdk:"rate_limit_per_hour"`
	ResolveAge         types.Int64  `tfsdk:"resolve_age"`
	DisabledProducts   types.Set    `tfsdk:"disabled_products"`
	DSN                types.String `tfsdk:"dsn"`
	SentryKey          types.String `tfsdk:"sentry_key"`
}

// resourceModel is the state of a rustrak_project resource.
type resourceModel struct {
	projectAttributes

	DeletionProtection types.Bool `tfsdk:"deletion_protection"`
}

// identityModel identifies a project for import blocks and resource identity.
type identityModel struct {
	ID types.Int64 `tfsdk:"id"`
}

// readFrom copies a project returned by the API into a.
func (a *projectAttributes) readFrom(ctx context.Context, project *rustrakapi.ProjectResponse) diag.Diagnostics {
	a.ID = types.Int64Value(int64(project.Id))
	a.Name = types.StringValue(project.Name)
	a.Slug = types.StringValue(project.Slug)
	a.Platform = common.StringFromNullable(project.Platform)
	a.RateLimitPerMinute = common.Int64FromNullable(project.RateLimitPerMinute)
	a.RateLimitPerHour = common.Int64FromNullable(project.RateLimitPerHour)
	a.ResolveAge = common.Int64FromNullable(project.ResolveAge)
	a.DSN = common.StringFromNullable(project.Dsn)
	a.SentryKey = common.StringFromNullable(project.SentryKey)

	products := make([]string, 0, len(project.DisabledProducts))
	for _, product := range project.DisabledProducts {
		products = append(products, string(product))
	}

	disabled, diags := types.SetValueFrom(ctx, types.StringType, products)
	a.DisabledProducts = disabled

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
// freshly created project needs no follow-up request.
func settingsRequest(ctx context.Context, plan resourceModel) (rustrakapi.UpdateProject, bool, diag.Diagnostics) {
	products, diags := disabledProducts(ctx, plan.DisabledProducts)
	if diags.HasError() {
		return rustrakapi.UpdateProject{}, false, diags
	}

	needed := !plan.RateLimitPerMinute.IsNull() ||
		!plan.RateLimitPerHour.IsNull() ||
		!plan.ResolveAge.IsNull() ||
		len(products) > 0

	body := rustrakapi.UpdateProject{
		RateLimitPerMinute: common.NullableInt64(plan.RateLimitPerMinute),
		RateLimitPerHour:   common.NullableInt64(plan.RateLimitPerHour),
		ResolveAge:         common.NullableInt64(plan.ResolveAge),
		DisabledProducts:   nullable.NewNullableWithValue(products),
	}

	return body, needed, diags
}

// updateRequest holds the full desired state of a project. Null optional
// settings are sent as null, which clears them; a null slug or platform is
// left out, because Rustrak cannot clear those.
func updateRequest(ctx context.Context, plan resourceModel) (rustrakapi.UpdateProject, diag.Diagnostics) {
	body, _, diags := settingsRequest(ctx, plan)

	body.Name = nullable.NewNullableWithValue(plan.Name.ValueString())
	body.Slug = common.OptionalString(plan.Slug)
	body.Platform = common.OptionalString(plan.Platform)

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
