// Package entity holds the data sources that find assets and folders:
// quality_entity, quality_entities and quality_folder.
package entity

import (
	"context"
	"fmt"

	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

var (
	_ datasource.DataSource                   = (*dataSource)(nil)
	_ datasource.DataSourceWithConfigure      = (*dataSource)(nil)
	_ datasource.DataSourceWithValidateConfig = (*dataSource)(nil)
)

// NewDataSource returns the quality_entity data source.
func NewDataSource() datasource.DataSource {
	return &dataSource{}
}

type dataSource struct {
	client *client.Client
}

func (d *dataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_entity"
}

func (d *dataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := selectorAttributes()
	attrs["id"] = schema.StringAttribute{
		Computed: true,
		Description: "The opaque entity id of the asset. Use it in an argument that takes an entity id, " +
			"for example a part of a `quality_data_product`. Never build, parse or change it yourself.",
	}
	attrs["identity_entity_ids"] = schema.ListAttribute{
		Computed:    true,
		ElementType: types.StringType,
		Description: "The opaque entity ids of every asset in the identity group of the asset, including the asset itself. " +
			"For example, a dbt model and its table are in one identity group.",
	}
	for name, a := range outputAttributes() {
		attrs[name] = a
	}
	resp.Schema = schema.Schema{
		Description: "Looks up an asset by its coordinates and returns its opaque entity id. " +
			"An asset is a table, a dbt model, a dashboard and so on. " +
			"Set exactly one identifier: `sql_fqn` or one of the identifier attributes. " +
			"The read fails if the asset does not exist.\n\n" +
			"To select the asset in a `quality_ownership` or a `quality_data_product`, use `resolver_ql`. " +
			"Select a single asset only if no folder or connection already selects the same assets. " +
			"See `quality_folder` and `quality_connection`.",
		Attributes: attrs,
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

type config interface {
	GetAttribute(ctx context.Context, p path.Path, target any) diag.Diagnostics
}

// rootValues reads the selector attributes from the top of the configuration.
func rootValues(ctx context.Context, cfg config) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	values := map[string]attr.Value{}
	for _, name := range append(selectorNames(), connectionIDAttr, platformAttr) {
		if name == sqlFqnAttr || name == connectionIDAttr || name == platformAttr {
			var v types.String
			diags.Append(cfg.GetAttribute(ctx, path.Root(name), &v)...)
			values[name] = v
			continue
		}
		var v types.Object
		diags.Append(cfg.GetAttribute(ctx, path.Root(name), &v)...)
		values[name] = v
	}
	return values, diags
}

// ValidateConfig checks that the configuration sets exactly one identifier.
// This is the shape of the required oneof synq.entities.v1.Identifier.id, not an API rule.
func (d *dataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	values, diags := rootValues(ctx, req.Config)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	_, _, diags = selectorFromValues(values, path.Empty())
	resp.Diagnostics.Append(diags...)
}

func (d *dataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	values, diags := rootValues(ctx, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	sel, ok, diags := selectorFromValues(values, path.Empty())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || !ok {
		return
	}
	res, diags := resolveSelectors(ctx, d.client, []selector{sel})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	identities, diags := types.ListValueFrom(ctx, types.StringType, res[0].identities)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	det, diags := readDetails(ctx, d.client, sel, res[0])
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.State.Raw = req.Config.Raw.Copy()
	for name, v := range map[string]attr.Value{
		"id":                  types.StringValue(res[0].entityID),
		"identity_entity_ids": identities,
		"name":                det.name,
		"type":                det.typ,
		"resolver_ql":         types.StringValue(common.StaticPathsQL([]string{res[0].entityID})),
	} {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), v)...)
	}
	// connection_id is also an input of the SQL name lookup. If the
	// configuration sets it, it stays as it is.
	if values[connectionIDAttr].IsNull() {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(connectionIDAttr), det.connectionID)...)
	}
}

// outputAttributes returns the computed attributes of quality_entity that
// describe the asset.
func outputAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name": schema.StringAttribute{
			Computed:    true,
			Description: "The name of the asset as the app shows it.",
		},
		"type": schema.StringAttribute{
			Computed: true,
			Description: "The type of the asset, for example `ENTITY_TYPE_SNOWFLAKE_TABLE`.\n\nKnown values: " +
				knownValues(entitiesv1.EntityType(0).Descriptor()) + ".",
		},
		"resolver_ql": schema.StringAttribute{
			Computed: true,
			Description: "A ResolverQL query that selects the asset. Use it as the `resolver_ql` " +
				"of a `quality_ownership` or of a data product part.",
		},
	}
}
