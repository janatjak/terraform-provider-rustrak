// SPDX-License-Identifier: MPL-2.0

package role

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ datasource.DataSource                     = (*roleDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*roleDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*roleDataSource)(nil)
)

// NewDataSource returns the rustrak_role data source.
func NewDataSource() datasource.DataSource {
	return &roleDataSource{}
}

type roleDataSource struct {
	client *client.Client
}

func (d *roleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (d *roleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up an existing role, such as one Rustrak created with the instance, by its ID or name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric role ID. Set exactly one of `id` and `name`.",
				Optional:            true,
				Computed:            true,
				Validators:          []validator.Int64{common.IDValidator()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Role name. Set exactly one of `id` and `name`.",
				Optional:            true,
				Computed:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description shown in the dashboard.",
				Computed:            true,
			},
			"permissions": schema.SetNestedAttribute{
				MarkdownDescription: "The permissions the role gives.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"resource": schema.StringAttribute{Computed: true, MarkdownDescription: "What the permission is for."},
						"action":   schema.StringAttribute{Computed: true, MarkdownDescription: "The action it allows."},
					},
				},
			},
		},
	}
}

func (d *roleDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *roleDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *roleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !common.RequireClient(d.client, &resp.Diagnostics) {
		return
	}

	var config model
	if !common.Append(&resp.Diagnostics, req.Config.Get(ctx, &config)) {
		return
	}

	role, err := d.find(ctx, config)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find "+errorSummary, err.Error())
		return
	}

	config.readFrom(role)
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}

func (d *roleDataSource) find(ctx context.Context, config model) (*rustrakapi.Role, error) {
	if !config.Name.IsNull() {
		return d.client.FindRoleByName(ctx, config.Name.ValueString())
	}

	id, err := common.ID32(config.ID)
	if err != nil {
		return nil, err
	}

	return d.client.GetRole(ctx, id)
}
