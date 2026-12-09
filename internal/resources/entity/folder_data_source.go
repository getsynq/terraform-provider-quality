package entity

import (
	"context"
	"fmt"
	"strings"

	foldersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/folders/v1"
	platformsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/platforms/v1"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

var (
	_ datasource.DataSource                     = (*folderDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*folderDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*folderDataSource)(nil)
)

// NewFolderDataSource returns the quality_folder data source.
func NewFolderDataSource() datasource.DataSource {
	return &folderDataSource{}
}

type folderDataSource struct {
	client *client.Client
}

type folderModel struct {
	FullName   types.List   `tfsdk:"full_name"`
	FolderOf   types.Object `tfsdk:"folder_of"`
	Deep       types.Bool   `tfsdk:"deep"`
	ID         types.String `tfsdk:"id"`
	Type       types.String `tfsdk:"type"`
	ResolverQL types.String `tfsdk:"resolver_ql"`
}

type folderOfModel struct {
	SqlFqn           types.String `tfsdk:"sql_fqn"`
	ConnectionID     types.String `tfsdk:"connection_id"`
	DataPlatformType types.String `tfsdk:"data_platform_type"`
	Up               types.Int64  `tfsdk:"up"`
}

func (d *folderDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_folder"
}

func (d *folderDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up a folder of the catalog, for example the schema of a warehouse, and returns its opaque id " +
			"and a ResolverQL query that selects its assets. Set exactly one of `full_name` and `folder_of`.\n\n" +
			"In a `quality_ownership` or a `quality_data_product`, prefer a folder to a list of assets, " +
			"because the selection then also includes the assets that are added to the folder later.",
		Attributes: map[string]schema.Attribute{
			"full_name": schema.ListAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "The names of the folders from the root of the catalog down to the folder, as the catalog shows them, " +
					"for example `[\"snowflake-prod\", \"ANALYTICS\", \"FINANCE\"]`. The first name is the root of the catalog, usually an integration. " +
					"The data source walks down one level at a time. If a level has no folder with the name, " +
					"or more than one, the read fails and lists the names at that level. " +
					"If the configuration sets `folder_of`, this attribute returns the full name of the folder that was found.",
				Validators: []validator.List{listvalidator.SizeAtLeast(1)},
			},
			"folder_of": schema.SingleNestedAttribute{
				Optional: true,
				Description: "Finds the folder of a table or view. The data source uses the breadcrumb of the table, " +
					"from the root down to the folder of the table. If the table is in more than one breadcrumb, " +
					"the read fails and lists them. In that case, use `full_name`.",
				Attributes: map[string]schema.Attribute{
					sqlFqnAttr: schema.StringAttribute{
						Required:    true,
						Description: "The SQL name of the table or view, for example `analytics.finance.orders`.",
					},
					connectionIDAttr: schema.StringAttribute{
						Optional: true,
						Description: "The id of the integration of the table. Set it if tables in more than one " +
							"integration have the same name.",
					},
					platformAttr: schema.StringAttribute{
						Optional: true,
						Description: "The data platform of the table. Set it if tables on more than one data platform " +
							"have the same name.\n\nKnown values: " +
							knownValues(platformsv1.DataPlatformType(0).Descriptor()) + ".",
					},
					"up": schema.Int64Attribute{
						Optional: true,
						Description: "How many levels to go up from the table. `1` is the folder that holds the table, " +
							"for example its schema, and `2` is the folder above it, for example its database. Defaults to `1`.",
						Validators: []validator.Int64{int64validator.AtLeast(1)},
					},
				},
			},
			"deep": schema.BoolAttribute{
				Optional: true,
				Description: "If true, `resolver_ql` also selects the assets in the sub-folders of the folder. " +
					"If false, it selects only the assets directly in the folder. Defaults to `true`.",
			},
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The opaque id of the folder. Never build, parse or change it yourself.",
			},
			"type": schema.StringAttribute{
				Computed: true,
				Description: "The type of the folder, for example `ENTITY_TYPE_DBT_PROJECT`. " +
					"It is `ENTITY_TYPE_UNSPECIFIED` if the API has no type for the folder, for example for the schema of a warehouse.",
			},
			"resolver_ql": schema.StringAttribute{
				Computed: true,
				Description: "A ResolverQL query that selects the assets in the folder. Use it as the `resolver_ql` " +
					"of a `quality_ownership` or of a data product part.",
			},
		},
	}
}

func (d *folderDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("full_name"), path.MatchRoot("folder_of")),
	}
}

func (d *folderDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *folderDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m folderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var folder *foldersv1.Folder
	var diags diag.Diagnostics
	if !m.FolderOf.IsNull() {
		var of folderOfModel
		resp.Diagnostics.Append(m.FolderOf.As(ctx, &of, basetypes.ObjectAsOptions{})...)
		if resp.Diagnostics.HasError() {
			return
		}
		var fullName []string
		folder, fullName, diags = d.folderOf(ctx, of)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		m.FullName, diags = types.ListValueFrom(ctx, types.StringType, fullName)
		resp.Diagnostics.Append(diags...)
	} else {
		var names []string
		resp.Diagnostics.Append(m.FullName.ElementsAs(ctx, &names, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		folder, diags = d.browse(ctx, names)
		resp.Diagnostics.Append(diags...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if folder.GetFolderEntityId() == "" {
		resp.Diagnostics.AddError("No folder id", "The Coalesce Quality API returned a folder with no folder_entity_id. Report this bug.")
		return
	}
	deep := m.Deep.IsNull() || m.Deep.ValueBool()
	m.ID = types.StringValue(folder.GetFolderEntityId())
	m.Type = types.StringValue(folder.GetType().String())
	m.ResolverQL = types.StringValue(common.InFolderQL(folder.GetFolderEntityId(), deep))
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// browse finds the folder with the full name, one level at a time.
func (d *folderDataSource) browse(ctx context.Context, names []string) (*foldersv1.Folder, diag.Diagnostics) {
	var diags diag.Diagnostics
	attr := path.Root("full_name")
	var parent *foldersv1.Folder
	for level, name := range names {
		req := &foldersv1.BrowseRequest{CollapseSingleChildFolders: proto.Bool(false)}
		if parent != nil {
			req.Parent = &foldersv1.BrowseRequest_ParentFolderEntityId{ParentFolderEntityId: parent.GetFolderEntityId()}
		}
		out, err := d.client.Folders().Browse(ctx, req)
		if err != nil {
			return nil, common.Diagnose("browse the folders", err, nil)
		}
		var matches []*foldersv1.Folder
		available := make([]string, 0, len(out.GetFolders()))
		for _, f := range out.GetFolders() {
			available = append(available, fmt.Sprintf("%q", f.GetName()))
			if f.GetName() == name {
				matches = append(matches, f)
			}
		}
		where := "at the root"
		if level > 0 {
			where = "in the folder " + quoteNames(names[:level])
		}
		switch len(matches) {
		case 1:
			parent = matches[0]
			continue
		case 0:
			list := "It has no folders."
			if len(available) > 0 {
				list = "These folders are there: " + strings.Join(available, ", ") + "."
			}
			diags.AddAttributeError(attr.AtListIndex(level), "Folder not found",
				fmt.Sprintf("The catalog has no folder %q %s. %s Names are case-sensitive.", name, where, list))
		default:
			list := make([]string, len(matches))
			for i, f := range matches {
				list[i] = fmt.Sprintf("- type = %q, platform = %q", f.GetType().String(), f.GetPlatform().String())
			}
			diags.AddAttributeError(attr.AtListIndex(level), "More than one folder has the name",
				fmt.Sprintf("The catalog has %d folders %q %s:\n%s\n\n"+
					"Use `folder_of` with a table of the folder to select one of them.", len(matches), name, where, strings.Join(list, "\n")))
		}
		return nil, diags
	}
	return parent, diags
}

// folderOf finds the folder of a table with GetFolderOf. It also gives the
// names of the folders from the root down to the folder, which is the path that
// browse finds.
func (d *folderDataSource) folderOf(ctx context.Context, of folderOfModel) (*foldersv1.Folder, []string, diag.Diagnostics) {
	attr := path.Root("folder_of")
	sel := selector{
		fqn:          of.SqlFqn.ValueString(),
		connectionID: of.ConnectionID.ValueString(),
		platform:     of.DataPlatformType.ValueString(),
		name:         sqlFqnAttr,
		attr:         attr.AtName(sqlFqnAttr),
		label:        fmt.Sprintf("sql_fqn %q", of.SqlFqn.ValueString()),
	}
	tables, diags := findTables(ctx, d.client, []selector{sel})
	if diags.HasError() {
		return nil, nil, diags
	}
	entityID := candidateEntityID(tables[0])
	out, err := d.client.Folders().GetFolderOf(ctx, &foldersv1.GetFolderOfRequest{
		EntityIds:                  []string{entityID},
		CollapseSingleChildFolders: proto.Bool(false),
	})
	if err != nil {
		return nil, nil, common.Diagnose("find the folder of the table "+sel.label, err, nil)
	}
	var crumbs [][]*foldersv1.Folder
	for _, b := range out.GetBreadcrumbsByEntityId()[entityID].GetBreadcrumbs() {
		fs := b.GetFolders()
		// A hidden placement is not shown when browsing, so it is not a folder that a user knows.
		if len(fs) == 0 || fs[len(fs)-1].GetRole() == foldersv1.FolderRole_FOLDER_ROLE_HIDDEN {
			continue
		}
		crumbs = append(crumbs, fs)
	}
	switch len(crumbs) {
	case 0:
		diags.AddAttributeError(attr, "Folder not found",
			fmt.Sprintf("The table with the SQL name %q is in no folder.", sel.fqn))
		return nil, nil, diags
	case 1:
	default:
		list := make([]string, len(crumbs))
		for i, fs := range crumbs {
			list[i] = "- " + quoteNames(breadcrumbNames(fs))
		}
		diags.AddAttributeError(attr, "More than one breadcrumb",
			fmt.Sprintf("The table with the SQL name %q is in more than one breadcrumb:\n%s\n\n"+
				"Set `full_name` to the folder that you want, in place of `folder_of`.", sel.fqn, strings.Join(list, "\n")))
		return nil, nil, diags
	}
	fs := crumbs[0]
	up := int64(1)
	if !of.Up.IsNull() {
		up = of.Up.ValueInt64()
	}
	if up > int64(len(fs)) {
		diags.AddAttributeError(attr.AtName("up"), "Not enough folders",
			fmt.Sprintf("The table with the SQL name %q has %d folders above it, %s. Set `up` to %d or less.",
				sel.fqn, len(fs), quoteNames(breadcrumbNames(fs)), len(fs)))
		return nil, nil, diags
	}
	at := int64(len(fs)) - up
	return fs[at], breadcrumbNames(fs[:at+1]), diags
}

// breadcrumbNames gives the names of the folders of a breadcrumb, root first:
// the path that browse finds. It does not use the full_name of a folder: for a
// folder that is an asset, full_name is the SQL name of the asset, for example
// ["localhost", "warehouse", "analytics"] for a Postgres schema whose browse
// path is ["tf-acc-warehouse", "analytics"].
func breadcrumbNames(fs []*foldersv1.Folder) []string {
	names := make([]string, 0, len(fs))
	for _, f := range fs {
		names = append(names, f.GetName())
		for _, e := range f.GetElidedFolders() {
			names = append(names, e.GetName())
		}
	}
	return names
}

func quoteNames(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = fmt.Sprintf("%q", n)
	}
	return "[" + strings.Join(q, ", ") + "]"
}
