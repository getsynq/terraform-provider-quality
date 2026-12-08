// Package entity holds the quality_entity data source.
package entity

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/getsynq/terraform-provider-quality/internal/client"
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
		Description: "The opaque entity id of the asset. Give it to an attribute that takes an entity id, " +
			"for example a part of a `quality_data_product`. Do not construct, parse or change it.",
	}
	attrs["identity_entity_ids"] = schema.ListAttribute{
		Computed:    true,
		ElementType: types.StringType,
		Description: "The opaque entity ids of all the assets in the identity group of the asset, the asset included. " +
			"For example, a dbt model and its table are in one identity group.",
	}
	resp.Schema = schema.Schema{
		Description: "Resolves the coordinates of an asset to its opaque entity id. " +
			"An asset is a table, a dbt model, a dashboard and so on. " +
			"Set exactly one identifier: `sql_fqn` or one of the identifier attributes. " +
			"If the asset does not exist, the read fails.",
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
	resp.State.Raw = req.Config.Raw.Copy()
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(res[0].entityID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("identity_entity_ids"), identities)...)
}
