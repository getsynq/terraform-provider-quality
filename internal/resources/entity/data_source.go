// Package entity holds the quality_entity data source.
package entity

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	resolvev1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/resolve/v1"
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/reflect/protoreflect"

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
	attrs := map[string]schema.Attribute{
		pathAttr: schema.StringAttribute{
			Optional: true,
			Description: "The Coalesce Quality path of the asset, or the entity id of the asset. " +
				"Set `path` or one identifier attribute.",
		},
		"id": schema.StringAttribute{
			Computed: true,
			Description: "The entity id of the asset. Other resources refer to the asset with it. " +
				"Use it as an opaque string.",
		},
		"resolved_path": schema.StringAttribute{
			Computed:    true,
			Description: "The Coalesce Quality path of the asset, as the server resolves the identifier.",
		},
		"identity_paths": schema.ListAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "All the Coalesce Quality paths of the identity group of the asset. " +
				"For example, a dbt model and its table are in one identity group.",
		},
	}
	for _, a := range arms {
		nested := map[string]schema.Attribute{}
		for name, desc := range a.fields {
			nested[name] = schema.StringAttribute{Optional: true, Description: desc}
		}
		attrs[a.name] = schema.SingleNestedAttribute{
			Optional:    true,
			Description: a.description + " Set `path` or one identifier attribute.",
			Attributes:  nested,
		}
	}
	resp.Schema = schema.Schema{
		Description: "Finds an asset of the Coalesce Quality workspace, for example a table or a dbt model, " +
			"and gives its entity id. Set exactly one identifier: `path` or one of the identifier attributes. " +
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

// ValidateConfig checks that the configuration sets exactly one identifier.
// This is the shape of the required oneof synq.entities.v1.Identifier.id, not an API rule.
func (d *dataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var set []string
	for _, name := range armNames() {
		isNull, isUnknown, diags := nullOrUnknown(ctx, req.Config, name)
		resp.Diagnostics.Append(diags...)
		if diags.HasError() {
			return
		}
		if isUnknown {
			return
		}
		if !isNull {
			set = append(set, name)
		}
	}
	if len(set) == 1 {
		return
	}
	names := make([]string, 0, len(armNames()))
	for _, n := range armNames() {
		names = append(names, "`"+n+"`")
	}
	detail := "Set exactly one of these attributes: " + strings.Join(names, ", ") + "."
	if len(set) == 0 {
		resp.Diagnostics.AddError("Missing identifier of the asset", "The configuration sets no identifier. "+detail)
		return
	}
	resp.Diagnostics.AddAttributeError(path.Root(set[1]), "Too many identifiers of the asset",
		fmt.Sprintf("The configuration sets %s. %s", strings.Join(set, " and "), detail))
}

type config interface {
	GetAttribute(ctx context.Context, p path.Path, target any) diag.Diagnostics
}

func nullOrUnknown(ctx context.Context, cfg config, name string) (isNull, isUnknown bool, diags diag.Diagnostics) {
	if name == pathAttr {
		var v types.String
		diags = cfg.GetAttribute(ctx, path.Root(name), &v)
		return v.IsNull(), v.IsUnknown(), diags
	}
	var v types.Object
	diags = cfg.GetAttribute(ctx, path.Root(name), &v)
	return v.IsNull(), v.IsUnknown(), diags
}

func (d *dataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	id, attrName, label, diags := identifierFromConfig(ctx, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	out, err := d.client.Resolve().BatchResolveIdentifiers(ctx, &resolvev1.BatchResolveIdentifiersRequest{
		Ids:            []*entitiesv1.Identifier{id},
		CheckExistence: true,
	})
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("find the asset "+label, err, func(field string) (path.Path, bool) {
			return mapField(field, attrName)
		})...)
		return
	}
	if len(out.GetResolvedIdentifiers()) == 0 {
		resp.Diagnostics.AddAttributeError(path.Root(attrName), "Asset not found",
			fmt.Sprintf("The Coalesce Quality API resolved no asset for %s. Check the identifier.", label))
		return
	}
	res := out.GetResolvedIdentifiers()[0]
	// A server that does not check the existence does not set exists. Then
	// the read accepts the resolved path.
	if res.Exists != nil && !res.GetExists() {
		resp.Diagnostics.AddAttributeError(path.Root(attrName), "Asset not found",
			fmt.Sprintf("The Coalesce Quality workspace has no asset for %s. "+
				"Check the identifier, or wait until the integration of the asset ingests it.", label))
		return
	}

	entityID := res.GetId().GetEntityId()
	if entityID == "" {
		// An entity is also named by its path, through the synq_path arm.
		entityID = res.GetSynqPath()
	}
	paths := res.GetIdentitySynqPaths()
	if paths == nil {
		paths = []string{}
	}
	identityPaths, diags := types.ListValueFrom(ctx, types.StringType, paths)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.State.Raw = req.Config.Raw.Copy()
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(entityID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resolved_path"), types.StringValue(res.GetSynqPath()))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("identity_paths"), identityPaths)...)
}

// identifierFromConfig builds the identifier from the attribute that the
// configuration sets. It returns the name of the attribute and a label of the
// identifier for the messages.
func identifierFromConfig(ctx context.Context, cfg config) (*entitiesv1.Identifier, string, string, diag.Diagnostics) {
	var diags diag.Diagnostics
	var p types.String
	diags.Append(cfg.GetAttribute(ctx, path.Root(pathAttr), &p)...)
	if diags.HasError() {
		return nil, "", "", diags
	}
	if !p.IsNull() {
		return &entitiesv1.Identifier{Id: &entitiesv1.Identifier_SynqPath{
			SynqPath: &entitiesv1.SynqPathIdentifier{Path: p.ValueString()},
		}}, pathAttr, fmt.Sprintf("the path %q", p.ValueString()), diags
	}

	for _, a := range arms {
		var obj types.Object
		diags.Append(cfg.GetAttribute(ctx, path.Root(a.name), &obj)...)
		if diags.HasError() {
			return nil, "", "", diags
		}
		if obj.IsNull() || obj.IsUnknown() {
			continue
		}
		id := &entitiesv1.Identifier{}
		m := id.ProtoReflect()
		fd := armDescriptor(a.name)
		sub := m.NewField(fd).Message()
		var parts []string
		for _, name := range slices.Sorted(maps.Keys(obj.Attributes())) {
			s, ok := obj.Attributes()[name].(types.String)
			if !ok || s.IsNull() || s.IsUnknown() {
				continue
			}
			sub.Set(sub.Descriptor().Fields().ByName(protoreflect.Name(name)), protoreflect.ValueOfString(s.ValueString()))
			parts = append(parts, fmt.Sprintf("%s = %q", name, s.ValueString()))
		}
		m.Set(fd, protoreflect.ValueOfMessage(sub))
		return id, a.name, fmt.Sprintf("%s { %s }", a.name, strings.Join(parts, ", ")), diags
	}
	diags.AddError("Missing identifier of the asset",
		"The configuration sets no identifier. Set `path` or one identifier attribute.")
	return nil, "", "", diags
}

// mapField maps a field path of a server violation, for example
// "ids[0].snowflake_table.table", to the attribute path. The synq_path arm is
// the attribute path.
func mapField(field, attrName string) (path.Path, bool) {
	rest, ok := strings.CutPrefix(field, "ids[0].")
	if !ok {
		return path.Empty(), false
	}
	if rest == "synq_path" || strings.HasPrefix(rest, "synq_path.") {
		return path.Root(pathAttr), true
	}
	if !strings.HasPrefix(rest, attrName) {
		return path.Empty(), false
	}
	return common.ParseFieldPath(rest)
}
