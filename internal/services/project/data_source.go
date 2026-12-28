// SPDX-License-Identifier: MPL-2.0

package project

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ datasource.DataSource                     = (*projectDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*projectDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*projectDataSource)(nil)
)

// NewDataSource returns the rustrak_project data source.
func NewDataSource() datasource.DataSource {
	return &projectDataSource{}
}

type projectDataSource struct {
	client *client.Client
}

func (d *projectDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (d *projectDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up an existing Rustrak project by its ID or slug, for example to pass its DSN to an " +
			"application whose project is managed elsewhere.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric project ID. Set exactly one of `id` and `slug`.",
				Optional:            true,
				Computed:            true,
				Validators:          []validator.Int64{common.IDValidator()},
			},
			"slug": schema.StringAttribute{
				MarkdownDescription: "Project slug. Set exactly one of `id` and `slug`.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name.",
				Computed:            true,
			},
			"platform": schema.StringAttribute{
				MarkdownDescription: "Platform of the project; null until one is set or assigned from the first event.",
				Computed:            true,
			},
			"rate_limit_per_minute": schema.Int64Attribute{
				MarkdownDescription: "Maximum events per minute the project accepts; null means no project limit.",
				Computed:            true,
			},
			"rate_limit_per_hour": schema.Int64Attribute{
				MarkdownDescription: "Maximum events per hour the project accepts; null means no project limit.",
				Computed:            true,
			},
			"resolve_age_hours": schema.Int64Attribute{
				MarkdownDescription: "Hours without a new event after which an issue is resolved; null means never.",
				Computed:            true,
			},
			"disabled_products": schema.SetAttribute{
				MarkdownDescription: "Products the project does not store.",
				ElementType:         types.StringType,
				Computed:            true,
			},
			"scrub_ip_addresses": schema.BoolAttribute{
				MarkdownDescription: "Whether the project leaves the client's IP address out of what it stores. A " +
					"server started with `RUSTRAK_SCRUB_IP_ADDRESSES` stores none for any project, whatever this says.",
				Computed: true,
			},
			"scrub_data": schema.BoolAttribute{
				MarkdownDescription: "Whether the project filters personal data before storing it. A server started " +
					"with `RUSTRAK_SCRUB_DATA` filters it in every project, whatever this says.",
				Computed: true,
			},
			"scrub_defaults": schema.BoolAttribute{
				MarkdownDescription: "Whether the project uses the default scrubbers. A server started with " +
					"`RUSTRAK_SCRUB_DEFAULTS` uses them, whatever this says. Either way they run only with `scrub_data` " +
					"or `RUSTRAK_SCRUB_DATA`.",
				Computed: true,
			},
			"sensitive_fields": schema.SetAttribute{
				MarkdownDescription: "Names of keys whose values the project filters as well, with `scrub_data` or " +
					"`RUSTRAK_SCRUB_DATA`; a text value that contains a name is filtered too.",
				ElementType: types.StringType,
				Computed:    true,
			},
			"safe_fields": schema.SetAttribute{
				MarkdownDescription: "Keys, or selectors, that `scrub_data` and `scrub_ip_addresses` skip. The rules in " +
					"`relay_pii_config` still apply to them.",
				ElementType: types.StringType,
				Computed:    true,
			},
			"relay_pii_config": schema.StringAttribute{
				MarkdownDescription: "Advanced data scrubbing rules, as JSON in the format of Sentry's " +
					"`relayPiiConfig`; null when there are none.",
				CustomType: jsontypes.NormalizedType{},
				Computed:   true,
			},
			"replay_rage_click_issues": schema.BoolAttribute{
				MarkdownDescription: "Whether a rage click in a session replay opens an issue.",
				Computed:            true,
			},
			"replay_hydration_error_issues": schema.BoolAttribute{
				MarkdownDescription: "Whether a React hydration error in a session replay opens an issue.",
				Computed:            true,
			},
			"dsn": schema.StringAttribute{
				MarkdownDescription: "DSN to configure SDKs with. Null when the token lacks the `client-keys:read` permission.",
				Computed:            true,
			},
			"sentry_key": schema.StringAttribute{
				MarkdownDescription: "Public key of the DSN. Null when the token lacks the `client-keys:read` permission.",
				Computed:            true,
			},
		},
	}
}

func (d *projectDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("slug")),
	}
}

func (d *projectDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *projectDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !common.RequireClient(d.client, &resp.Diagnostics) {
		return
	}

	var config projectAttributes
	if !common.Append(&resp.Diagnostics, req.Config.Get(ctx, &config)) {
		return
	}

	project, err := d.find(ctx, config)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find "+errorSummary, err.Error())
		return
	}

	resp.Diagnostics.Append(config.readFrom(ctx, project)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}

func (d *projectDataSource) find(ctx context.Context, config projectAttributes) (*rustrakapi.ProjectResponse, error) {
	if !config.Slug.IsNull() {
		return d.client.FindProjectBySlug(ctx, config.Slug.ValueString())
	}

	id, err := common.ID32(config.ID)
	if err != nil {
		return nil, err
	}

	return d.client.GetProject(ctx, id)
}
