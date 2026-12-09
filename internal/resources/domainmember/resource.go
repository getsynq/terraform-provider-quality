// Package domainmember holds the quality_domain_member resource.
package domainmember

import (
	"context"
	"fmt"
	"strings"

	membersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/domains/members/v1"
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
	_ resource.ResourceWithConfigure   = (*domainMemberResource)(nil)
	_ resource.ResourceWithImportState = (*domainMemberResource)(nil)
)

// NewResource returns the quality_domain_member resource.
func NewResource() resource.Resource {
	return &domainMemberResource{}
}

type domainMemberResource struct {
	client *client.Client
}

type domainMemberModel struct {
	ID       types.String `tfsdk:"id"`
	DomainID types.String `tfsdk:"domain_id"`
	UserID   types.String `tfsdk:"user_id"`
}

func (r *domainMemberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_member"
}

func (r *domainMemberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A member of a domain: one pair of a domain and a workspace user. " +
			"Creating the resource adds the user to the domain, and destroying it removes the user from the domain. " +
			"Changing any argument forces replacement. " +
			"If the user is already a member of the domain, the create fails, so import the pair instead. " +
			"To import a pair, use `<domain_id>/<user_id>`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The pair, as `<domain_id>/<user_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"domain_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the domain: the `id` of a `quality_domain`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"user_id": schema.StringAttribute{
				Required: true,
				Description: "The UUID of the user. Get it from the `id` of a `quality_user` resource " +
					"or data source.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *domainMemberResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("The quality_domain_member resource expects *client.Client, got %T. Report this bug.", req.ProviderData))
		return
	}
	r.client = c
}

func pairID(domainID, userID string) string {
	return domainID + "/" + userID
}

// memberPathMapper maps the field paths of an AddDomainMembers or a
// RemoveDomainMembers violation to the attributes. The request has one user.
func memberPathMapper(field string) (path.Path, bool) {
	switch {
	case field == "domain_id":
		return path.Root("domain_id"), true
	case field == "user_ids" || strings.HasPrefix(field, "user_ids["):
		return path.Root("user_id"), true
	}
	return path.Empty(), false
}

// isMember reads the members of the domain and tells if the user is one. The
// API has no read of one pair, so the read lists every member of the domain.
func (r *domainMemberResource) isMember(ctx context.Context, domainID, userID string) (bool, error) {
	res, err := r.client.DomainMembers().ListDomainMembers(ctx, &membersv1.ListDomainMembersRequest{DomainId: domainID})
	if err != nil {
		return false, err
	}
	for _, m := range res.GetMemberships() {
		if m.GetUserId() == userID {
			return true, nil
		}
	}
	return false, nil
}

// alreadyMember is the error of a create for a pair that exists. The destroy
// would remove a membership that OpenTofu did not add.
func alreadyMember(domainID, userID string) error {
	return status.Errorf(codes.AlreadyExists, "the user %q is already a member of the domain %q", userID, domainID)
}

func (r *domainMemberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainMemberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	domainID, userID := plan.DomainID.ValueString(), plan.UserID.ValueString()
	member, err := r.isMember(ctx, domainID, userID)
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("add the domain member: cannot read the domain members", err, memberPathMapper)...)
		return
	}
	if member {
		resp.Diagnostics.Append(common.Diagnose("add the domain member", alreadyMember(domainID, userID), nil)...)
		return
	}
	_, err = r.client.DomainMembers().AddDomainMembers(ctx, &membersv1.AddDomainMembersRequest{
		DomainId: domainID,
		UserIds:  []string{userID},
	})
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("add the domain member", err, memberPathMapper)...)
		return
	}
	plan.ID = types.StringValue(pairID(domainID, userID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainMemberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainMemberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	domainID, userID := state.DomainID.ValueString(), state.UserID.ValueString()
	member, err := r.isMember(ctx, domainID, userID)
	if common.NotFound(ctx, resp, "read the domain member", err, member, memberPathMapper) {
		return
	}
	state.ID = types.StringValue(pairID(domainID, userID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is not reachable: a change of each configured attribute replaces the
// resource.
func (r *domainMemberResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan domainMemberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(pairID(plan.DomainID.ValueString(), plan.UserID.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainMemberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainMemberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DomainMembers().RemoveDomainMembers(ctx, &membersv1.RemoveDomainMembersRequest{
		DomainId: state.DomainID.ValueString(),
		UserIds:  []string{state.UserID.ValueString()},
	})
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("remove the domain member", err, memberPathMapper)...)
	}
}

func (r *domainMemberResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	domainID, userID, ok := strings.Cut(req.ID, "/")
	if !ok || domainID == "" || userID == "" || strings.Contains(userID, "/") {
		resp.Diagnostics.AddError("Cannot import the domain member",
			fmt.Sprintf("The import ID %q is not in the form `<domain_id>/<user_id>`. "+
				"For example: `tofu import quality_domain_member.alice_finance <domain_id>/<user_id>`.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), pairID(domainID, userID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain_id"), domainID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("user_id"), userID)...)
}
