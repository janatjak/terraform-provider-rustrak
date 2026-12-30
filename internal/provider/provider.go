// SPDX-License-Identifier: MPL-2.0

// Package provider implements the Rustrak provider for OpenTofu and Terraform.
package provider

import (
	"context"
	"fmt"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/alertchannel"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/alertrule"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/apitoken"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/cronmonitor"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/metricmonitor"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/project"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/projectmember"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/retention"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/role"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/server"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/teammember"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/uptimemonitor"
)

// Environment variables read when the provider block leaves the matching
// attribute unset.
const (
	// EnvEndpoint holds the instance's base URL.
	EnvEndpoint = "RUSTRAK_ENDPOINT"

	// EnvToken holds the API token.
	EnvToken = "RUSTRAK_TOKEN"
)

var _ provider.Provider = (*rustrakProvider)(nil)

// New returns a constructor for the provider; version is set at build time.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &rustrakProvider{version: version}
	}
}

type rustrakProvider struct {
	version string
}

type providerModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Token    types.String `tfsdk:"token"`
}

func (p *rustrakProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "rustrak"
	resp.Version = p.version
}

func (p *rustrakProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a self-hosted [Rustrak](https://github.com/rustrak/rustrak) instance.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Base URL of the Rustrak instance, for example `https://rustrak.example.com`, with its path " +
					"when Rustrak is served under one (`https://example.com/rustrak`). " +
					"Can also be set with the `" + EnvEndpoint + "` environment variable. Required: there is no default.",
				Optional: true,
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "Rustrak API token. Can also be set with the `" + EnvToken + "` environment variable. " +
					"May come from an ephemeral value, so it never has to be stored in state.",
				Optional:  true,
				Sensitive: true,
			},
		},
	}
}

func (p *rustrakProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	if !common.Append(&resp.Diagnostics, req.Config.Get(ctx, &config)) {
		return
	}

	// A value that depends on a resource not created yet is unknown while
	// planning. Leave the provider unconfigured instead of failing; resources
	// report it if they actually need the API in this run.
	if config.Endpoint.IsUnknown() || config.Token.IsUnknown() {
		tflog.Debug(ctx, "Provider configuration contains unknown values, skipping configuration")
		return
	}

	endpoint := valueOrEnv(config.Endpoint, EnvEndpoint)
	token := valueOrEnv(config.Token, EnvToken)

	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Missing Rustrak endpoint",
			"Set `endpoint` in the provider block or the "+EnvEndpoint+" environment variable.")
	}

	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing Rustrak API token",
			"Set `token` in the provider block or the "+EnvToken+" environment variable.")
	}

	if resp.Diagnostics.HasError() {
		return
	}

	ctx = tflog.MaskAllFieldValuesStrings(ctx, token)

	c, err := client.New(client.Config{
		Endpoint:  endpoint,
		Token:     token,
		UserAgent: fmt.Sprintf("terraform-provider-rustrak/%s (core %s)", p.version, req.TerraformVersion),
	})
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Invalid Rustrak provider configuration", err.Error())
		return
	}

	serverVersion, err := c.ServerVersion(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to reach Rustrak",
			fmt.Sprintf("Checking the server version at %s failed: %s", c.Endpoint, err))

		return
	}

	if !client.VersionSupported(serverVersion) {
		resp.Diagnostics.AddWarning("Unsupported Rustrak version",
			fmt.Sprintf("The server at %s runs Rustrak %s; this provider is tested with %s and later. "+
				"Some resources may not work.", c.Endpoint, serverVersion, client.MinServerVersion))
	}

	tflog.Debug(ctx, "Configured Rustrak client", map[string]any{
		"endpoint":       c.Endpoint,
		"server_version": serverVersion,
	})

	resp.DataSourceData = c
	resp.ResourceData = c
	resp.EphemeralResourceData = c
}

func (p *rustrakProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		alertchannel.NewResource,
		alertrule.NewResource,
		apitoken.NewResource,
		cronmonitor.NewResource,
		metricmonitor.NewResource,
		project.NewResource,
		projectmember.NewResource,
		retention.NewResource,
		role.NewResource,
		teammember.NewResource,
		uptimemonitor.NewResource,
	}
}

func (p *rustrakProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		alertchannel.NewDataSource,
		project.NewDataSource,
		role.NewDataSource,
		server.NewDataSource,
		teammember.NewDataSource,
		teammember.NewMembersDataSource,
	}
}

func valueOrEnv(v types.String, env string) string {
	if !v.IsNull() && v.ValueString() != "" {
		return v.ValueString()
	}

	return os.Getenv(env)
}
