package user

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/users/v1/usersv1grpc"
	usersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/users/v1"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

var (
	_ resource.ResourceWithConfigure   = (*userResource)(nil)
	_ resource.ResourceWithImportState = (*userResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*userResource)(nil)
)

// NewResource returns the quality_user resource.
func NewResource() resource.Resource {
	return &userResource{}
}

type userResource struct {
	client *client.Client
}

type userResourceModel struct {
	ID        types.String `tfsdk:"id"`
	Email     types.String `tfsdk:"email"`
	Roles     types.Set    `tfsdk:"roles"`
	FirstName types.String `tfsdk:"first_name"`
	LastName  types.String `tfsdk:"last_name"`
	Status    types.String `tfsdk:"status"`
}

func (r *userResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (r *userResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A member of the Coalesce Quality workspace and the roles of the member. " +
			"If the email has no user, the create makes the user. No invitation email is sent. " +
			"The destroy removes each role, and the last role removes the user from the workspace. " +
			"The user account stays. The API client must be an Admin of the workspace. " +
			"The API refuses a change of the roles of the API client itself. " +
			"Import a member with its email.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The UUID of the user.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"email": schema.StringAttribute{
				Required: true,
				Description: "The email of the user. If the email has no user, the create makes one. " +
					"A change of the email replaces the resource. A change of the letter case only does not.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(emailChanged, "A change of the email replaces the resource.",
						"A change of the email replaces the resource."),
				},
			},
			"roles": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The full set of roles of the user in the workspace. " + roleValuesText() + ". " +
					"A role that a person adds in the app shows as a change in the next plan.",
			},
			"first_name": schema.StringAttribute{
				Computed: true,
				Description: "The first name of the user. The provider does not set it, " +
					"as the API sets a name only on a user that it creates.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"last_name": schema.StringAttribute{
				Computed: true,
				Description: "The last name of the user. The provider does not set it, " +
					"as the API sets a name only on a user that it creates.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Computed: true,
				Description: "How far the user is in joining the workspace. " + statusValuesText() + ". " +
					"A user that the create adds has the status `USER_STATUS_SETUP_PENDING` for some minutes. " +
					"The provider does not wait for it.",
			},
		},
	}
}

func roleValuesText() string {
	return "Known values: " + enumValues(usersv1.UserRole_name)
}

func statusValuesText() string {
	return "Known values: " + enumValues(usersv1.UserStatus_name)
}

// enumValues lists the enum value names except the zero value, in number order.
func enumValues(names map[int32]string) string {
	var nums []int32
	for n := range names {
		if n != 0 {
			nums = append(nums, n)
		}
	}
	slices.Sort(nums)
	out := make([]string, len(nums))
	for i, n := range nums {
		out[i] = "`" + names[n] + "`"
	}
	return strings.Join(out, ", ")
}

func emailChanged(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString())
}

func (r *userResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("The quality_user resource expects *client.Client, got %T. Report this bug.", req.ProviderData))
		return
	}
	r.client = c
}

// userPathMapper maps the field paths of a BatchSetUserRoles violation to the
// attributes. The request has one entry.
func userPathMapper(field string) (path.Path, bool) {
	rest, ok := strings.CutPrefix(field, "users[0]")
	if !ok {
		return path.Empty(), false
	}
	rest = strings.TrimPrefix(rest, ".")
	switch {
	case rest == "identity":
		return path.Root("email"), true
	case rest == "roles" || strings.HasPrefix(rest, "roles["):
		return path.Root("roles"), true
	}
	return path.Empty(), false
}

// rolesToProto converts the role names of the set to enum values. A name that
// the provider does not know cannot be sent.
func rolesToProto(ctx context.Context, set types.Set) ([]usersv1.UserRole, diag.Diagnostics) {
	var names []string
	diags := set.ElementsAs(ctx, &names, false)
	if diags.HasError() {
		return nil, diags
	}
	slices.Sort(names)
	roles := make([]usersv1.UserRole, 0, len(names))
	for _, n := range names {
		v, ok := usersv1.UserRole_value[n]
		if !ok {
			diags.AddAttributeError(path.Root("roles"), "Unknown role",
				fmt.Sprintf("This provider version does not know the role %q. %s. "+
					"If the role is new in Coalesce Quality, upgrade the provider.", n, roleValuesText()))
			continue
		}
		roles = append(roles, usersv1.UserRole(v))
	}
	return roles, diags
}

// fromAPI writes the stored user into m. The email keeps the letter case of m
// if the two are equal without case.
func (m *userResourceModel) fromAPI(u *usersv1.User) diag.Diagnostics {
	m.ID = types.StringValue(u.GetId())
	if !strings.EqualFold(m.Email.ValueString(), u.GetEmail()) || m.Email.IsNull() || m.Email.IsUnknown() {
		m.Email = types.StringValue(u.GetEmail())
	}
	names := make([]string, 0, len(u.GetRoles()))
	for _, role := range u.GetRoles() {
		names = append(names, role.String())
	}
	slices.Sort(names)
	set, diags := types.SetValueFrom(context.Background(), types.StringType, slices.Compact(names))
	m.Roles = set
	m.FirstName = types.StringValue(u.GetFirstName())
	m.LastName = types.StringValue(u.GetLastName())
	m.Status = types.StringValue(u.GetStatus().String())
	return diags
}

// identity names the user in a request. A new user has only an email.
func (m *userResourceModel) identity() string {
	if id := m.ID.ValueString(); !m.ID.IsUnknown() && id != "" {
		return "synq:" + id
	}
	return "email:" + m.Email.ValueString()
}

func (r *userResource) users() usersv1grpc.UsersServiceClient {
	return r.client.Users()
}

func (r *userResource) setRolesRequest(ctx context.Context, m *userResourceModel, dryRun bool) (*usersv1.BatchSetUserRolesRequest, diag.Diagnostics) {
	roles, diags := rolesToProto(ctx, m.Roles)
	if diags.HasError() {
		return nil, diags
	}
	return &usersv1.BatchSetUserRolesRequest{
		Users:  []*usersv1.UserRolesEntry{{Identity: m.identity(), Roles: roles}},
		DryRun: dryRun,
	}, diags
}

// alreadyMember is the error of a create for an email that is a member. The
// create would take over the roles of a member that OpenTofu does not manage.
func alreadyMember(email string) error {
	return status.Errorf(codes.AlreadyExists, "the user %q is already a member of the workspace", email)
}

func (r *userResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return
	}
	creating := req.State.Raw.IsNull()
	if !creating && req.Plan.Raw.Equal(req.State.Raw) {
		return
	}
	var plan userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	unknown, err := common.ConfiguredUnknown(req.Config.Raw, req.Plan.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Cannot check the plan", err.Error())
		return
	}
	action := "update the user"
	if creating {
		action = "create the user"
	}
	resp.Diagnostics.Append(common.CheckPlan(ctx, common.PlanCheck{
		RPC:               usersv1grpc.UsersService_BatchSetUserRoles_FullMethodName,
		HasValidateOnly:   true,
		ConfiguredUnknown: unknown,
		Action:            action,
		Mapper:            userPathMapper,
		Send: func(ctx context.Context) error {
			rq, diags := r.setRolesRequest(ctx, &plan, true)
			if diags.HasError() {
				// The apply shows the same error. Do not send a request that
				// misses a role.
				return nil
			}
			res, err := r.users().BatchSetUserRoles(ctx, rq)
			if err != nil {
				return err
			}
			if creating && len(res.GetResults()) == 1 && res.GetResults()[0].GetOutcome() != usersv1.UserRolesOutcome_USER_ROLES_OUTCOME_ADDED_TO_WORKSPACE {
				return alreadyMember(plan.Email.ValueString())
			}
			return nil
		},
	})...)
	if !resp.Diagnostics.HasError() && !unknown {
		_, diags := rolesToProto(ctx, plan.Roles)
		resp.Diagnostics.Append(diags...)
	}
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	email := plan.Email.ValueString()
	existing, err := r.users().GetByEmail(ctx, &usersv1.GetByEmailRequest{Email: email})
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("create the user: cannot read the user", err, nil)...)
		return
	}
	if existing.GetUser() != nil {
		resp.Diagnostics.Append(common.Diagnose("create the user", alreadyMember(email), nil)...)
		return
	}
	plan.ID = types.StringNull()
	r.apply(ctx, &plan, "create the user", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	r.apply(ctx, &plan, "update the user", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// apply sends BatchSetUserRoles with the roles of m and writes the stored user
// into m.
func (r *userResource) apply(ctx context.Context, m *userResourceModel, action string, diags *diag.Diagnostics) {
	rq, d := r.setRolesRequest(ctx, m, false)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	res, err := r.users().BatchSetUserRoles(ctx, rq)
	if err != nil {
		diags.Append(common.Diagnose(action, err, userPathMapper)...)
		return
	}
	if len(res.GetResults()) != 1 || res.GetResults()[0].GetUser() == nil {
		diags.AddError("Cannot "+action, "The Coalesce Quality API returned no user. Report this bug with the server response.")
		return
	}
	diags.Append(m.fromAPI(res.GetResults()[0].GetUser())...)
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	res, err := r.users().GetByEmail(ctx, &usersv1.GetByEmailRequest{Email: state.Email.ValueString()})
	if common.NotFound(ctx, resp, "read the user", err, res.GetUser() != nil, nil) {
		return
	}
	resp.Diagnostics.Append(state.fromAPI(res.GetUser())...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Remove the stored roles, not the roles of the state: a role that a
	// person added in the app must not keep the user in the workspace.
	res, err := r.users().GetByEmail(ctx, &usersv1.GetByEmailRequest{Email: state.Email.ValueString()})
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("delete the user: cannot read the user", err, nil)...)
		return
	}
	u := res.GetUser()
	if u == nil {
		return
	}
	for _, role := range u.GetRoles() {
		_, err := r.users().RemoveUserRole(ctx, &usersv1.RemoveUserRoleRequest{Identity: "synq:" + u.GetId(), Role: role})
		if err = common.IgnoreNotFound(err); err != nil {
			resp.Diagnostics.Append(common.Diagnose(fmt.Sprintf("delete the user: cannot remove the role %s", role), err, nil)...)
			return
		}
	}
}

func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !strings.Contains(req.ID, "@") {
		resp.Diagnostics.AddError("Cannot import the user",
			fmt.Sprintf("The import ID %q is not an email. Import a user with its email, for example `tofu import quality_user.alice alice@example.com`.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("email"), req.ID)...)
}
