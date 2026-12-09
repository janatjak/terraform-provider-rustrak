// SPDX-License-Identifier: MPL-2.0

// Package teammember implements the rustrak_team_member resource and data source
// and the rustrak_team_members data source.
package teammember

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ datasource.DataSource              = (*memberDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*memberDataSource)(nil)
)

// NewDataSource returns the rustrak_team_member data source.
func NewDataSource() datasource.DataSource {
	return &memberDataSource{}
}

type memberDataSource struct {
	client *client.Client
}

type model struct {
	Email     types.String `tfsdk:"email"`
	ID        types.Int64  `tfsdk:"id"`
	Role      types.String `tfsdk:"role"`
	Active    types.Bool   `tfsdk:"active"`
	Primary   types.Bool   `tfsdk:"primary"`
	TwoFactor types.Bool   `tfsdk:"two_factor_enabled"`
}

func (d *memberDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_member"
}

func (d *memberDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a user of the instance by email address, for example to give them roles " +
			"with `rustrak_project_member`. Needs the `users:read` permission.",
		Attributes: map[string]schema.Attribute{
			"email": schema.StringAttribute{
				MarkdownDescription: "Email address of the user, compared without regard to case.",
				Required:            true,
			},
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric user ID.",
				Computed:            true,
			},
			"role": schema.StringAttribute{
				MarkdownDescription: "Instance role: `admin` (holds everything) or `member` (holds what roles give).",
				Computed:            true,
			},
			"active": schema.BoolAttribute{
				MarkdownDescription: "Whether the user can sign in.",
				Computed:            true,
			},
			"primary": schema.BoolAttribute{
				MarkdownDescription: "Whether the user is the instance's first owner.",
				Computed:            true,
			},
			"two_factor_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the user signs in with a code from an authenticator app.",
				Computed:            true,
			},
		},
	}
}

func (d *memberDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *memberDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !common.RequireClient(d.client, &resp.Diagnostics) {
		return
	}

	var config model
	if !common.Append(&resp.Diagnostics, req.Config.Get(ctx, &config)) {
		return
	}

	found, err := d.client.FindTeamMemberByEmail(ctx, config.Email.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the Rustrak user", err.Error())
		return
	}

	// The email stays as configured: the lookup ignores case, and a data
	// source must not change a value it was given.
	member := modelFrom(found)
	member.Email = config.Email

	resp.Diagnostics.Append(resp.State.Set(ctx, member)...)
}

// modelFrom copies a user returned by the API into a model. The email is
// the stored one, which Rustrak keeps in lower case.
func modelFrom(member *rustrakapi.TeamMemberResponse) model {
	return model{
		Email:     types.StringValue(member.Email),
		ID:        types.Int64Value(int64(member.Id)),
		Role:      types.StringValue(string(member.Role)),
		Active:    types.BoolValue(member.IsActive),
		Primary:   types.BoolValue(member.IsPrimary),
		TwoFactor: types.BoolValue(member.TwoFactorEnabled),
	}
}
