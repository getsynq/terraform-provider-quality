// Package user holds the quality_user data source.
package user

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	usersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/users/v1"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

var (
	_ datasource.DataSource              = (*dataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*dataSource)(nil)
)

// NewDataSource returns the quality_user data source.
func NewDataSource() datasource.DataSource {
	return &dataSource{}
}

type dataSource struct {
	client *client.Client
}

type dataSourceModel struct {
	Email      types.String `tfsdk:"email"`
	ID         types.String `tfsdk:"id"`
	FirstName  types.String `tfsdk:"first_name"`
	LastName   types.String `tfsdk:"last_name"`
	Identities types.List   `tfsdk:"identities"`
	Roles      types.Set    `tfsdk:"roles"`
	Status     types.String `tfsdk:"status"`
	CreatedAt  types.String `tfsdk:"created_at"`
}

func (d *dataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (d *dataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a member of the Coalesce Quality workspace by email. " +
			"If the workspace has no member with the email, the read fails.",
		Attributes: map[string]schema.Attribute{
			"email": schema.StringAttribute{
				Required:    true,
				Description: "The email of the member.",
			},
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The UUID of the user.",
			},
			"first_name": schema.StringAttribute{
				Computed:    true,
				Description: "The first name of the user.",
			},
			"last_name": schema.StringAttribute{
				Computed:    true,
				Description: "The last name of the user.",
			},
			"identities": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The canonical identity strings of the user. " +
					"The list has the identity of the user id and each linked alias, for example `email:<email>`.",
			},
			"roles": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The roles of the user in the workspace. " +
					"The set is empty if the user has no role that the API can manage. " +
					"Known values: " + enumValues(usersv1.UserRole_name) + ".",
			},
			"status": schema.StringAttribute{
				Computed: true,
				Description: "How far the user is in joining the workspace. " +
					"Known values: " + enumValues(usersv1.UserStatus_name) + ".",
			},
			"created_at": schema.StringAttribute{
				Computed:    true,
				Description: "The time of the creation of the user account, in RFC 3339 format.",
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
	var data dataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	email := data.Email.ValueString()

	out, err := d.client.Users().GetByEmail(ctx, &usersv1.GetByEmailRequest{Email: email})
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("read the user", err, func(field string) (path.Path, bool) {
			if field == "email" {
				return path.Root("email"), true
			}
			return path.Empty(), false
		})...)
		return
	}
	u := out.GetUser()
	if u == nil {
		resp.Diagnostics.AddAttributeError(path.Root("email"), "User not found",
			fmt.Sprintf("The Coalesce Quality workspace has no member with the email %q. "+
				"Check the email, or add the user to the workspace.", email))
		return
	}

	data.ID = types.StringValue(u.GetId())
	data.FirstName = types.StringValue(u.GetFirstName())
	data.LastName = types.StringValue(u.GetLastName())
	data.Status = types.StringValue(u.GetStatus().String())
	data.CreatedAt = timestamp(u.GetCreatedAt())

	ids, diags := types.ListValueFrom(ctx, types.StringType, nonNil(u.GetIdentities()))
	resp.Diagnostics.Append(diags...)
	roles := make([]attr.Value, 0, len(u.GetRoles()))
	for _, r := range u.GetRoles() {
		roles = append(roles, types.StringValue(r.String()))
	}
	roleSet, diags := types.SetValue(types.StringType, roles)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	data.Identities = ids
	data.Roles = roleSet

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func timestamp(ts *timestamppb.Timestamp) types.String {
	if ts == nil {
		return types.StringNull()
	}
	return types.StringValue(ts.AsTime().UTC().Format(time.RFC3339Nano))
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// enumValues lists the names of an enum in the order of their numbers,
// without the zero value.
func enumValues(names map[int32]string) string {
	nums := slices.Sorted(maps.Keys(names))
	var out []string
	for _, i := range nums {
		if i != 0 {
			out = append(out, "`"+names[i]+"`")
		}
	}
	return strings.Join(out, ", ")
}
