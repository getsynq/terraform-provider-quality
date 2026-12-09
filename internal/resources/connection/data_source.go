// Package connection holds the quality_connection data source.
package connection

import (
	"context"
	"fmt"
	"strings"

	integrationsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/integrations/v1"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

var (
	_ datasource.DataSource              = (*dataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*dataSource)(nil)
)

// NewDataSource returns the quality_connection data source.
func NewDataSource() datasource.DataSource {
	return &dataSource{}
}

type dataSource struct {
	client *client.Client
}

type model struct {
	Title      types.String `tfsdk:"title"`
	ID         types.String `tfsdk:"id"`
	Platform   types.String `tfsdk:"platform"`
	ResolverQL types.String `tfsdk:"resolver_ql"`
}

func (d *dataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connection"
}

func (d *dataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up an integration of the Coalesce Quality workspace by its title, for example a data " +
			"warehouse or a dbt project. It returns the id of the integration and a ResolverQL query that selects " +
			"its assets. If no integration has the title, or more than one has it, the read fails and lists the titles.",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Required:    true,
				Description: "The title of the integration as the app shows it. It is case-sensitive.",
			},
			"id": schema.StringAttribute{
				Computed: true,
				Description: "The id of the integration. Use it in a `connection_id` argument, " +
					"for example of `quality_entity`.",
			},
			"platform": schema.StringAttribute{
				Computed: true,
				Description: "The data platform of the integration, for example `DATA_PLATFORM_TYPE_SNOWFLAKE`. " +
					"It is `DATA_PLATFORM_TYPE_UNSPECIFIED` for an integration that is not a data warehouse or a database.",
			},
			"resolver_ql": schema.StringAttribute{
				Computed: true,
				Description: "A ResolverQL query that selects the assets of the integration. Use it as the `resolver_ql` " +
					"of a `quality_ownership` or of a data product part.",
			},
		},
	}
}

func (d *dataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("The data source expected *client.Client, got %T. Report this bug to the provider developers.", req.ProviderData))
		return
	}
	d.client = c
}

func (d *dataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m model
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	title := m.Title.ValueString()
	out, err := d.client.Integrations().ListIntegrations(ctx, &integrationsv1.ListIntegrationsRequest{})
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("list the integrations", err, nil)...)
		return
	}
	var matches []*integrationsv1.Integration
	titles := make([]string, 0, len(out.GetIntegrations()))
	for _, in := range out.GetIntegrations() {
		titles = append(titles, fmt.Sprintf("%q", in.GetTitle()))
		if in.GetTitle() == title {
			matches = append(matches, in)
		}
	}
	attr := path.Root("title")
	switch len(matches) {
	case 0:
		list := "The workspace has no integrations."
		if len(titles) > 0 {
			list = "These integrations are there: " + strings.Join(titles, ", ") + "."
		}
		resp.Diagnostics.AddAttributeError(attr, "Integration not found",
			fmt.Sprintf("The Coalesce Quality workspace has no integration with the title %q. %s", title, list))
		return
	case 1:
	default:
		list := make([]string, len(matches))
		for i, in := range matches {
			list[i] = fmt.Sprintf("- platform = %q, disabled = %t", in.GetPlatform().String(), in.GetDisabled())
		}
		resp.Diagnostics.AddAttributeError(attr, "More than one integration has the title",
			fmt.Sprintf("The Coalesce Quality workspace has %d integrations with the title %q:\n%s\n\n"+
				"Give each integration a different title in the app.", len(matches), title, strings.Join(list, "\n")))
		return
	}
	in := matches[0]
	if in.GetId() == "" {
		resp.Diagnostics.AddAttributeError(attr, "No integration id",
			"The Coalesce Quality API returned an integration with no id. Report this bug.")
		return
	}
	m.ID = types.StringValue(in.GetId())
	m.Platform = types.StringValue(in.GetPlatform().String())
	m.ResolverQL = types.StringValue(common.WithIntegrationIDsQL(in.GetId()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
