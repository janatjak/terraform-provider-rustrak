// SPDX-License-Identifier: MPL-2.0

package teammember

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ datasource.DataSource              = (*membersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*membersDataSource)(nil)
)

// NewMembersDataSource returns the rustrak_team_members data source.
func NewMembersDataSource() datasource.DataSource {
	return &membersDataSource{}
}

type membersDataSource struct {
	client *client.Client
}

type membersModel struct {
	Members []model `tfsdk:"members"`
}

func (d *membersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_members"
}

func (d *membersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Every user of the instance. Unlike the `rustrak_team_member` data source, it does " +
			"not fail for someone who has no account, so a configuration can tell who has one, for example to " +
			"import the accounts that already exist into the `rustrak_team_member` resource. Needs the " +
			"`users:read` permission.",
		Attributes: map[string]schema.Attribute{
			"members": schema.ListNestedAttribute{
				MarkdownDescription: "The users, ordered by email address.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"email": schema.StringAttribute{
							MarkdownDescription: "Email address as Rustrak stores it: ASCII letters in lower case, except " +
								"in accounts from before Rustrak normalised addresses.",
							Computed: true,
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
				},
			},
		},
	}
}

func (d *membersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *membersDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !common.RequireClient(d.client, &resp.Diagnostics) {
		return
	}

	members, err := d.client.ListTeamMembers(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to list the Rustrak users", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, membersFrom(members))...)
}

// membersFrom orders the users by email, so the list only changes when the
// users do.
func membersFrom(members []rustrakapi.TeamMemberResponse) membersModel {
	sorted := slices.SortedFunc(slices.Values(members), func(a, b rustrakapi.TeamMemberResponse) int {
		return strings.Compare(a.Email, b.Email)
	})

	result := membersModel{Members: make([]model, 0, len(sorted))}
	for i := range sorted {
		result.Members = append(result.Members, modelFrom(&sorted[i]))
	}

	return result
}
