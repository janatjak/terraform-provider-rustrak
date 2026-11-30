// SPDX-License-Identifier: MPL-2.0

// Package server implements the rustrak_server data source.
package server

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ datasource.DataSource              = (*dataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*dataSource)(nil)
)

// NewDataSource returns the rustrak_server data source.
func NewDataSource() datasource.DataSource {
	return &dataSource{}
}

type dataSource struct {
	client *client.Client
}

type model struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Version  types.String `tfsdk:"version"`
}

func (d *dataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server"
}

func (d *dataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Information about the Rustrak instance the provider is connected to.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Base URL of the instance, as configured in the provider.",
				Computed:            true,
			},
			"version": schema.StringAttribute{
				MarkdownDescription: "Rustrak version the server reports, for example `0.36.0`.",
				Computed:            true,
			},
		},
	}
}

func (d *dataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *dataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !common.RequireClient(d.client, &resp.Diagnostics) {
		return
	}

	version, err := d.client.ServerVersion(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the Rustrak server version", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, model{
		Endpoint: types.StringValue(d.client.Endpoint),
		Version:  types.StringValue(version),
	})...)
}
