// Package provider implements the Coalesce Quality provider for OpenTofu and Terraform.
package provider

import (
	"context"

	qualityoauth "github.com/getsynq/quality-oauth-go"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/resources/alert"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
	"github.com/getsynq/terraform-provider-quality/internal/resources/connection"
	"github.com/getsynq/terraform-provider-quality/internal/resources/dataproduct"
	"github.com/getsynq/terraform-provider-quality/internal/resources/domain"
	"github.com/getsynq/terraform-provider-quality/internal/resources/domainmember"
	"github.com/getsynq/terraform-provider-quality/internal/resources/entity"
	"github.com/getsynq/terraform-provider-quality/internal/resources/integration"
	"github.com/getsynq/terraform-provider-quality/internal/resources/owner"
	"github.com/getsynq/terraform-provider-quality/internal/resources/ownership"
	"github.com/getsynq/terraform-provider-quality/internal/resources/user"
)

var _ provider.Provider = (*qualityProvider)(nil)

// New returns the provider factory that providerserver.Serve needs.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &qualityProvider{version: version}
	}
}

// NewWithClient returns a provider factory whose provider uses c and ignores
// the target and the credentials of the provider block and the environment.
// Unit tests use it with the client of fakeapi.Start.
func NewWithClient(version string, c *client.Client) func() provider.Provider {
	return func() provider.Provider {
		return &qualityProvider{version: version, client: c}
	}
}

type qualityProvider struct {
	version string
	// client is set only by NewWithClient.
	client *client.Client
}

type providerModel struct {
	Region       types.String `tfsdk:"region"`
	Endpoint     types.String `tfsdk:"endpoint"`
	ClientID     types.String `tfsdk:"client_id"`
	ClientSecret types.String `tfsdk:"client_secret"`
}

func (p *qualityProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "quality"
	resp.Version = p.version
}

func (p *qualityProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage Coalesce Quality owners, ownerships, data products, domains and alerts.",
		Attributes: map[string]schema.Attribute{
			"region": schema.StringAttribute{
				Optional:    true,
				Description: "The Coalesce Quality region: `eu`, `us` or `au`. The default is `" + qualityoauth.DefaultRegion + "`. Can also come from `" + qualityoauth.RegionEnvVar + "`.",
			},
			"endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "The API endpoint as `host:port`. It overrides `region`. Can also come from `" + qualityoauth.EndpointEnvVar + "`.",
			},
			"client_id": schema.StringAttribute{
				Optional:    true,
				Description: "The client ID of an API client. Can also come from `" + qualityoauth.ClientIDEnvVar + "`.",
			},
			"client_secret": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The client secret of an API client. Can also come from `" + qualityoauth.ClientSecretEnvVar + "`. Do not write it in the configuration.",
			},
		},
	}
}

func (p *qualityProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if p.client != nil {
		setData(resp, p.client)
		return
	}

	env := qualityoauth.EnvCredentialFromEnv()
	if env.Kind == qualityoauth.EnvCredentialToken && cfg.ClientID.IsNull() {
		resp.Diagnostics.AddError("Cannot configure the Coalesce Quality provider",
			"The provider supports only client credentials. "+qualityoauth.TokenEnvVar+" is set, but "+
				qualityoauth.ClientIDEnvVar+" and "+qualityoauth.ClientSecretEnvVar+" are not.")
		return
	}
	// If the block sets a region or an endpoint, the environment does not apply.
	region, endpoint := firstSet(cfg.Region, ""), firstSet(cfg.Endpoint, "")
	if region == "" && endpoint == "" {
		region = qualityoauth.Getenv(qualityoauth.RegionEnvVar)
		endpoint = qualityoauth.Getenv(qualityoauth.EndpointEnvVar)
	}
	c, err := client.New(ctx, client.Config{
		Region:       region,
		Endpoint:     endpoint,
		ClientID:     firstSet(cfg.ClientID, env.ClientID),
		ClientSecret: firstSet(cfg.ClientSecret, env.ClientSecret),
		UserAgent:    "terraform-provider-quality/" + p.version,
	})
	if err != nil {
		resp.Diagnostics.AddError("Cannot configure the Coalesce Quality provider", err.Error())
		return
	}
	setData(resp, c)
}

// setData gives the client to the resources and data sources, and to the resolver_ql equality check.
func setData(resp *provider.ConfigureResponse, c *client.Client) {
	common.SetResolverQLTranslator(common.NewResolverQLTranslator(c.Conn))
	resp.ResourceData = c
	resp.DataSourceData = c
}

func (p *qualityProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		alert.NewResource,
		dataproduct.NewResource,
		domain.NewResource,
		domainmember.NewResource,
		integration.NewResource,
		owner.NewResource,
		ownership.NewResource,
		user.NewResource,
	}
}

func (p *qualityProvider) DataSources(context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		connection.NewDataSource,
		entity.NewDataSource,
		entity.NewEntitiesDataSource,
		entity.NewFolderDataSource,
		user.NewDataSource,
	}
}

func firstSet(v types.String, fallback string) string {
	if !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
		return v.ValueString()
	}
	return fallback
}
