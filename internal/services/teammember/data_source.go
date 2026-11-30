// SPDX-License-Identifier: MPL-2.0

// Package teammember implements the rustrak_team_member data source.
package teammember

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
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
	IsActive  types.Bool   `tfsdk:"is_active"`
	IsPrimary types.Bool   `tfsdk:"is_primary"`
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
			"is_active": schema.BoolAttribute{
				MarkdownDescription: "Whether the user can sign in.",
				Computed:            true,
			},
			"is_primary": schema.BoolAttribute{
				MarkdownDescription: "Whether the user is the instance's first owner.",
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

	member, err := d.client.FindTeamMemberByEmail(ctx, config.Email.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the Rustrak user", err.Error())
		return
	}

	config.ID = types.Int64Value(int64(member.Id))
	config.Role = types.StringValue(string(member.Role))
	config.IsActive = types.BoolValue(member.IsActive)
	config.IsPrimary = types.BoolValue(member.IsPrimary)

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
