package entity

import (
	"context"
	"fmt"
	"slices"

	platformsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/platforms/v1"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

var (
	_ datasource.DataSource              = (*entitiesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*entitiesDataSource)(nil)
)

const sqlFqnsAttr = "sql_fqns"

// NewEntitiesDataSource returns the quality_entities data source.
func NewEntitiesDataSource() datasource.DataSource {
	return &entitiesDataSource{}
}

type entitiesDataSource struct {
	client *client.Client
}

type entitiesModel struct {
	SqlFqns          types.Set    `tfsdk:"sql_fqns"`
	ConnectionID     types.String `tfsdk:"connection_id"`
	DataPlatformType types.String `tfsdk:"data_platform_type"`
	IDs              types.Set    `tfsdk:"ids"`
	ResolverQL       types.String `tfsdk:"resolver_ql"`
}

func (d *entitiesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_entities"
}

func (d *entitiesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up the SQL names of tables and views and returns their opaque entity ids, in one call. " +
			"Each name must match exactly one asset. If a name matches no asset or more than one, " +
			"the read fails and lists each problem.\n\n" +
			"Select assets by name only if no folder or connection already selects the same assets. " +
			"See `quality_folder` and `quality_connection`. A folder also selects the assets that are added to it later.",
		Attributes: map[string]schema.Attribute{
			sqlFqnsAttr: schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The SQL names of the tables and views, for example `analytics.finance.orders`.",
			},
			connectionIDAttr: schema.StringAttribute{
				Optional: true,
				Description: "The id of the integration of the tables. Set it if tables in more than one integration " +
					"have the same name. It applies to every name.",
			},
			platformAttr: schema.StringAttribute{
				Optional: true,
				Description: "The data platform of the tables. Set it if tables on more than one data platform " +
					"have the same name. It applies to every name.\n\nKnown values: " +
					knownValues(platformsv1.DataPlatformType(0).Descriptor()) + ".",
			},
			"ids": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The opaque entity ids of the assets. Never build, parse or change them yourself.",
			},
			"resolver_ql": schema.StringAttribute{
				Computed: true,
				Description: "A ResolverQL query that selects the assets. Use it as the `resolver_ql` " +
					"of a `quality_ownership` or of a data product part.",
			},
		},
	}
}

func (d *entitiesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *entitiesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m entitiesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var fqns []string
	resp.Diagnostics.Append(m.SqlFqns.ElementsAs(ctx, &fqns, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	slices.Sort(fqns)
	sels := make([]selector, len(fqns))
	for i, fqn := range fqns {
		sels[i] = selector{
			fqn:          fqn,
			connectionID: m.ConnectionID.ValueString(),
			platform:     m.DataPlatformType.ValueString(),
			name:         sqlFqnAttr,
			attr:         path.Root(sqlFqnsAttr).AtSetValue(types.StringValue(fqn)),
			label:        fmt.Sprintf("sql_fqn %q", fqn),
		}
	}
	ids := []string{}
	if len(sels) > 0 {
		res, diags := resolveSelectors(ctx, d.client, sels)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		for _, r := range res {
			if !slices.Contains(ids, r.entityID) {
				ids = append(ids, r.entityID)
			}
		}
	}
	slices.Sort(ids)
	set, diags := types.SetValueFrom(ctx, types.StringType, ids)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	m.IDs = set
	m.ResolverQL = types.StringValue(common.StaticPathsQL(ids))
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
