// SPDX-License-Identifier: MPL-2.0

package alertchannel

import (
	"context"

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
	_ datasource.DataSource                     = (*channelDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*channelDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*channelDataSource)(nil)
)

// NewDataSource returns the rustrak_alert_channel data source.
func NewDataSource() datasource.DataSource {
	return &channelDataSource{}
}

type channelDataSource struct {
	client *client.Client
}

type dataSourceModel struct {
	ID      types.Int64  `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	Type    types.String `tfsdk:"type"`
	Enabled types.Bool   `tfsdk:"enabled"`
}

func (d *channelDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_alert_channel"
}

func (d *channelDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up an existing alert channel by its ID or name, for example to point alert rules " +
			"at a channel managed elsewhere. Credentials are not exposed. Needs `integrations:read`, or any " +
			"`alert-rules` permission on some project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric channel ID. Set exactly one of `id` and `name`.",
				Optional:            true,
				Computed:            true,
				Validators:          []validator.Int64{common.IDValidator()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Channel name. Set exactly one of `id` and `name`.",
				Optional:            true,
				Computed:            true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Provider type: `webhook`, `custom_webhook`, `email` or `slack`.",
				Computed:            true,
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether alerts go out through this channel.",
				Computed:            true,
			},
		},
	}
}

func (d *channelDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *channelDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *channelDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !common.RequireClient(d.client, &resp.Diagnostics) {
		return
	}

	var config dataSourceModel
	if !common.Append(&resp.Diagnostics, req.Config.Get(ctx, &config)) {
		return
	}

	channel, err := d.find(ctx, config)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find "+errorSummary, err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, dataSourceModel{
		ID:      types.Int64Value(int64(channel.Id)),
		Name:    types.StringValue(channel.Name),
		Type:    types.StringValue(string(channel.ProviderType)),
		Enabled: types.BoolValue(channel.IsEnabled),
	})...)
}

func (d *channelDataSource) find(ctx context.Context, config dataSourceModel) (*rustrakapi.AlertIntegration, error) {
	if !config.Name.IsNull() {
		return d.client.FindAlertChannelByName(ctx, config.Name.ValueString())
	}

	id, err := common.ID32(config.ID)
	if err != nil {
		return nil, err
	}

	return d.client.FindAlertChannelByID(ctx, id)
}
