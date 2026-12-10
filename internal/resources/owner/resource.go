// Package owner holds the quality_owner resource.
package owner

import (
	"context"
	"fmt"
	"strings"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/owners/v1/ownersv1grpc"
	ownersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/owners/v1"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	gen "github.com/getsynq/terraform-provider-quality/internal/generated/owner"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

var (
	_ resource.ResourceWithConfigure   = (*ownerResource)(nil)
	_ resource.ResourceWithImportState = (*ownerResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*ownerResource)(nil)
)

const kind = "owner"

// validateOnlyEnabled tells if the plan check can send validate_only. Nil
// means client.ValidateOnlyEnabled. Tests set it.
var validateOnlyEnabled func(rpc string) bool

// NewResource returns the quality_owner resource.
func NewResource() resource.Resource {
	return &ownerResource{}
}

type ownerResource struct {
	client *client.Client
}

func (r *ownerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_owner"
}

func (r *ownerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = common.WithNamespacePlan(gen.Schema())
	resp.Schema.Description = "An owner is a team or a person that you can assign assets to, together with " +
		"the notification channels (`contacts`) that receive the alerts about those assets. " +
		"A `quality_ownership` assigns assets to an owner, so an owner gets no alerts until at least one " +
		"ownership assigns it some assets.\n\n" +
		"To import an owner, use its `id`. The provider does not change an owner that an integration syncs. " +
		"To take over an owner that another tool manages, set `expected_config_namespace`."
}

func (r *ownerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("The quality_owner resource expects *client.Client, got %T. Report this bug.", req.ProviderData))
		return
	}
	r.client = c
}

// pathMapper maps the field paths of an UpsertOwner violation to the
// attributes. The attribute contacts is the flattened ContactList, so
// "contacts.contacts[0]" is the attribute path "contacts[0]".
func pathMapper(field string) (path.Path, bool) {
	if rest, ok := strings.CutPrefix(field, "contacts.contacts"); ok {
		field = "contacts" + rest
	}
	return common.ParseFieldPath(field)
}

// upsertRequest builds the upsert of m. etag is the etag of the last read, or
// nil on create. stored is the config namespace of the last read.
func upsertRequest(ctx context.Context, m gen.Model, etag *string, stored string, validateOnly bool) (*ownersv1.UpsertOwnerRequest, diag.Diagnostics) {
	req, diags := m.ToProto(ctx)
	if diags.HasError() {
		return nil, diags
	}
	req.Etag = etag
	req.ConfigNamespace = proto.String(common.Namespace)
	req.ExpectedConfigNamespace = common.ExpectedNamespace(stored)
	req.ValidateOnly = validateOnly
	return req, diags
}

// get reads the owner. found is false if it does not exist.
func (r *ownerResource) get(ctx context.Context, id string) (*ownersv1.Owner, bool, error) {
	res, err := r.client.Owners().BatchGetOwners(ctx, &ownersv1.BatchGetOwnersRequest{Ids: []string{id}})
	if err != nil {
		return nil, false, err
	}
	o, ok := res.GetOwners()[id]
	return o, ok && o != nil, nil
}

// fromAPI writes the stored owner into m.
func fromAPI(ctx context.Context, m *gen.Model, o *ownersv1.Owner) diag.Diagnostics {
	prior := m.ConfigNamespace
	diags := m.FromProto(ctx, o)
	m.ConfigNamespace = common.ReadNamespace(prior, o.GetConfigNamespace())
	return diags
}

// guard runs the namespace guard. expected is the expected_config_namespace of
// the plan.
func guard(op common.Operation, o *ownersv1.Owner, expected types.String) diag.Diagnostics {
	return common.CheckOwnership(op, kind, o.GetId(), o.GetConfigNamespace(), o.GetSource().String(), common.StringValue(expected))
}

func (r *ownerResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return
	}
	creating := req.State.Raw.IsNull()
	if !creating {
		changed, diags := common.UpdatePlanned(ctx, req, resp)
		resp.Diagnostics.Append(diags...)
		if !changed || diags.HasError() {
			return
		}
	}
	var plan gen.Model
	resp.Diagnostics.Append(resp.Plan.Get(ctx, &plan)...)
	var etag *string
	var state gen.Model
	if !creating {
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		etag = common.Etag(state.Etag)
	}
	if !creating {
		if d := common.CheckPlannedUpdate("owner", state.Id.ValueString(), state.ConfigNamespace, plan.ExpectedConfigNamespace); d.HasError() {
			resp.Diagnostics.Append(d...)
			return
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	unknown, err := common.ConfiguredUnknown(req.Config.Raw, resp.Plan.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Cannot check the plan", err.Error())
		return
	}
	action := "update the owner"
	if creating {
		action = "create the owner"
	}
	resp.Diagnostics.Append(common.CheckPlan(ctx, common.PlanCheck{
		RPC:               ownersv1grpc.OwnersService_UpsertOwner_FullMethodName,
		HasValidateOnly:   true,
		Enabled:           validateOnlyEnabled,
		ConfiguredUnknown: unknown,
		Action:            action,
		Mapper:            pathMapper,
		Send: func(ctx context.Context) error {
			rq, diags := upsertRequest(ctx, plan, etag, common.StringValue(state.ConfigNamespace), true)
			if diags.HasError() {
				// The apply shows the same error.
				return nil
			}
			rq.Id = common.IDOrNew(plan.Id)
			_, err := r.client.Owners().UpsertOwner(ctx, rq)
			return err
		},
	})...)
}

func (r *ownerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gen.Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Id = types.StringValue(common.IDOrNew(plan.Id))
	r.upsert(ctx, &plan, nil, "", "create the owner", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ownerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state gen.Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	stored, found, err := r.get(ctx, state.Id.ValueString())
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("update the owner: cannot read the owner", err, nil)...)
		return
	}
	if found {
		resp.Diagnostics.Append(guard(common.OpUpdate, stored, plan.ExpectedConfigNamespace)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	plan.Id = state.Id
	r.upsert(ctx, &plan, common.Etag(state.Etag), stored.GetConfigNamespace(), "update the owner", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// upsert writes m and sets m from the stored owner. stored is the config
// namespace of the last read.
func (r *ownerResource) upsert(ctx context.Context, m *gen.Model, etag *string, stored, action string, diags *diag.Diagnostics) {
	rq, d := upsertRequest(ctx, *m, etag, stored, false)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	res, err := r.client.Owners().UpsertOwner(ctx, rq)
	if err != nil {
		diags.Append(common.Diagnose(action, err, pathMapper)...)
		return
	}
	if res.GetOwner() == nil {
		diags.AddError("Cannot "+action, "The Coalesce Quality API returned no owner. Report this bug with the server response.")
		return
	}
	diags.Append(fromAPI(ctx, m, res.GetOwner())...)
}

func (r *ownerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gen.Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The import sets only the id, so a state with no etag comes from an import.
	importing := state.Etag.IsNull()
	o, found, err := r.get(ctx, state.Id.ValueString())
	if importing && err == nil && !found {
		resp.Diagnostics.AddError("Cannot import the owner",
			fmt.Sprintf("The owner %q does not exist. Check the id in the import.", state.Id.ValueString()))
		return
	}
	if common.NotFound(ctx, resp, "read the owner", err, found, nil) {
		return
	}
	if importing {
		resp.Diagnostics.Append(guard(common.OpImport, o, types.StringNull())...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	resp.Diagnostics.Append(fromAPI(ctx, &state, o)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ownerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gen.Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.Id.ValueString()
	stored, found, err := r.get(ctx, id)
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("delete the owner: cannot read the owner", err, nil)...)
		return
	}
	if !found {
		return
	}
	resp.Diagnostics.Append(guard(common.OpDelete, stored, types.StringNull())...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err = r.client.Owners().DeleteOwner(ctx, &ownersv1.DeleteOwnerRequest{
		Id:              id,
		Etag:            common.Etag(state.Etag),
		ConfigNamespace: proto.String(common.Namespace),
	})
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("delete the owner", err, nil)...)
	}
}

func (r *ownerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
