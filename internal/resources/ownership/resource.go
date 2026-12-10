// Package ownership holds the quality_ownership resource.
package ownership

import (
	"context"
	"fmt"
	"strings"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/owners/v1/ownersv1grpc"
	dataproductsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/dataproducts/v2"
	ownersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/owners/v1"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	gen "github.com/getsynq/terraform-provider-quality/internal/generated/ownership"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

var (
	_ resource.ResourceWithConfigure   = (*ownershipResource)(nil)
	_ resource.ResourceWithImportState = (*ownershipResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*ownershipResource)(nil)
)

const kind = "ownership"

// validateOnlyEnabled tells if the plan check can send validate_only. Nil
// means client.ValidateOnlyEnabled. Tests set it.
var validateOnlyEnabled func(rpc string) bool

// NewResource returns the quality_ownership resource.
func NewResource() resource.Resource {
	return &ownershipResource{}
}

type ownershipResource struct {
	client *client.Client
}

func (r *ownershipResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ownership"
}

func (r *ownershipResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = common.WithNamespacePlan(gen.Schema())
	resp.Schema.Description = "An ownership assigns a set of assets to an owner and sets how the alerts about " +
		"those assets reach the owner. In the app, ownerships show as the \"Owned assets\" of an owner. " +
		"An owner can have many ownerships. Deleting the owner deletes all of its ownerships.\n\n" +
		"To import an ownership, use its `id`. The provider does not import or change an ownership whose owner " +
		"another tool manages. If the configuration does not set an `alert` field, the provider keeps the stored " +
		"value, so a change made in the app does not show up as drift in the plan."
}

func (r *ownershipResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("The quality_ownership resource expects *client.Client, got %T. Report this bug.", req.ProviderData))
		return
	}
	r.client = c
}

const (
	ownerPrefix       = "owner-"
	dataproductPrefix = "dataproduct-"
)

// upsertRequest builds the upsert of m. etag is the etag of the last read, or
// nil on create.
func upsertRequest(ctx context.Context, m gen.Model, etag *string, validateOnly bool) (*ownersv1.UpsertOwnershipRequest, diag.Diagnostics) {
	req, diags := m.ToProto(ctx)
	if diags.HasError() {
		return nil, diags
	}
	req.Etag = etag
	req.ConfigNamespace = proto.String(common.Namespace)
	req.ValidateOnly = validateOnly
	return req, diags
}

// getOwnership reads the ownership. found is false if it does not exist.
func (r *ownershipResource) getOwnership(ctx context.Context, id string) (*ownersv1.Ownership, bool, error) {
	res, err := r.client.Owners().BatchGetOwnerships(ctx, &ownersv1.BatchGetOwnershipsRequest{Ids: []string{id}})
	if err != nil {
		return nil, false, err
	}
	o, ok := res.GetOwnerships()[id]
	return o, ok && o != nil, nil
}

// getOwner reads the owner of an ownership. found is false if it does not exist.
func (r *ownershipResource) getOwner(ctx context.Context, id string) (*ownersv1.Owner, bool, error) {
	res, err := r.client.Owners().BatchGetOwners(ctx, &ownersv1.BatchGetOwnersRequest{Ids: []string{id}})
	if err != nil {
		return nil, false, err
	}
	o, ok := res.GetOwners()[id]
	return o, ok && o != nil, nil
}

// guard reads the owner of the stored ownership and runs the namespace guard.
// An ownership has no config namespace of its own: the namespace of its owner
// covers it. If the owner is gone, the guard passes. An ownership has no take
// over: the take over of its owner moves it too. So the guard refuses an
// import, an update and a delete under an owner of another tool.
func (r *ownershipResource) guard(ctx context.Context, op common.Operation, o *ownersv1.Ownership) diag.Diagnostics {
	var diags diag.Diagnostics
	owner, found, err := r.getOwner(ctx, o.GetOwnerId())
	if err = common.IgnoreNotFound(err); err != nil {
		diags.Append(common.Diagnose(fmt.Sprintf("%s the ownership: cannot read its owner", op), err, nil)...)
		return diags
	}
	if !found {
		return diags
	}
	if ns := owner.GetConfigNamespace(); common.Foreign(ns) {
		diags.AddError(fmt.Sprintf("Cannot %s the ownership: another tool manages its owner", op),
			fmt.Sprintf("The ownership %q belongs to the owner %q, which has the config namespace %q. "+
				"Another tool manages the owner and its ownerships, so the provider does not %s the ownership.\n\n%s",
				o.GetId(), o.GetOwnerId(), ns, op, takeOverOwner(ns)))
		return diags
	}
	return common.CheckOwnership(op, kind, o.GetId(), owner.GetConfigNamespace(), "", "")
}

// foreignOwner is the error of a write under an owner that another config
// namespace manages.
func foreignOwner(action, ownerID, namespace string) diag.Diagnostic {
	return diag.NewAttributeErrorDiagnostic(path.Root("owner_id"),
		fmt.Sprintf("Cannot %s: another tool manages its owner", action),
		fmt.Sprintf("The owner %q has the config namespace %q. Another tool manages the owner and its "+
			"ownerships, so the provider does not write an ownership of this owner. "+
			"Manage the ownership in the tool that uses the config namespace %q, or set another owner_id.\n\n%s",
			ownerID, namespace, namespace, takeOverOwner(namespace)))
}

// takeOverOwner tells how to take over the ownerships of an owner of the
// config namespace namespace.
func takeOverOwner(namespace string) string {
	return fmt.Sprintf("To manage the ownerships of this owner with OpenTofu, take the owner over first: "+
		"set `expected_config_namespace = %q` in its `quality_owner` resource and apply only that resource "+
		"(`-target` with its address). The take over moves the ownerships of the owner too. "+
		"Then add or import the ownerships.", namespace)
}

// sameID tells if a configured id and a stored id name the same object. The
// API accepts an id with the entity prefix and returns the bare id.
func sameID(configured, stored, prefix string) bool {
	return strings.TrimPrefix(configured, prefix) == strings.TrimPrefix(stored, prefix)
}

// fromAPI writes the stored ownership into m. If m has an id in the entity
// form, for example `owner-<uuid>`, and the stored id is the same, m keeps its
// form, so that the plan converges.
func fromAPI(ctx context.Context, m *gen.Model, o *ownersv1.Ownership) diag.Diagnostics {
	o = proto.CloneOf(o)
	if prior := m.OwnerId.ValueString(); !m.OwnerId.IsNull() && !m.OwnerId.IsUnknown() && sameID(prior, o.GetOwnerId(), ownerPrefix) {
		o.OwnerId = prior
	}
	if prior := priorDataproductID(ctx, *m); prior != "" && o.GetSelection().HasDataproductId() &&
		sameID(prior, o.GetSelection().GetDataproductId(), dataproductPrefix) {
		o.GetSelection().SetDataproductId(prior)
	}
	// An ownership with no alert config reads as the zero config, so that
	// each alert field has a known value in the state. A field that the
	// configuration does not set then plans its stored value, not null.
	if !o.HasAlert() {
		o.SetAlert(&ownersv1.AlertConfig{})
	}
	prior := m.ConfigNamespace
	diags := m.FromProto(ctx, o)
	// An ownership has the namespace of its owner. If the owner has none,
	// keep the value of the last write.
	m.ConfigNamespace = common.ReadNamespace(prior, o.GetOwnerConfigNamespace())
	return diags
}

// selection returns the selection of m, or nil if it is null or unknown.
func selection(ctx context.Context, m gen.Model) *gen.OwnershipSelectionModel {
	if m.Selection.IsNull() || m.Selection.IsUnknown() {
		return nil
	}
	var sel gen.OwnershipSelectionModel
	if diags := m.Selection.As(ctx, &sel, basetypes.ObjectAsOptions{}); diags.HasError() {
		return nil
	}
	return &sel
}

// selections returns the known resolver_ql of the selection of m.
func selections(ctx context.Context, m gen.Model) []common.Selection {
	sel := selection(ctx, m)
	if sel == nil || sel.Query.IsNull() || sel.Query.IsUnknown() {
		return nil
	}
	var q gen.OwnershipQueryModel
	if diags := sel.Query.As(ctx, &q, basetypes.ObjectAsOptions{}); diags.HasError() {
		return nil
	}
	if q.ResolverQl.IsNull() || q.ResolverQl.IsUnknown() {
		return nil
	}
	return []common.Selection{{
		Path: path.Root("selection").AtName("query").AtName("resolver_ql"),
		Text: q.ResolverQl.ValueString(),
	}}
}

// priorDataproductID returns the known dataproduct_id of the selection of m, or "".
func priorDataproductID(ctx context.Context, m gen.Model) string {
	sel := selection(ctx, m)
	if sel == nil || sel.DataproductId.IsNull() || sel.DataproductId.IsUnknown() {
		return ""
	}
	return sel.DataproductId.ValueString()
}

func (r *ownershipResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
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
	if resp.Diagnostics.HasError() {
		return
	}
	action := "update the ownership"
	if creating {
		action = "create the ownership"
	}

	// The refusal of a write under an owner of another tool. The server
	// refuses it too, but this error shows at plan time.
	var owner *ownersv1.Owner
	var ownerErr error
	ownerRead := false
	if !plan.OwnerId.IsNull() && !plan.OwnerId.IsUnknown() {
		var found bool
		owner, found, ownerErr = r.getOwner(ctx, plan.OwnerId.ValueString())
		ownerRead = true
		if !found {
			owner = nil
		}
		if ns := owner.GetConfigNamespace(); ownerErr == nil && ns != "" && ns != common.Namespace {
			resp.Diagnostics.Append(foreignOwner(action, plan.OwnerId.ValueString(), ns))
			return
		}
	}

	unknown, err := common.ConfiguredUnknown(req.Config.Raw, resp.Plan.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Cannot check the plan", err.Error())
		return
	}
	refs := []common.Reference{{
		Kind: "owner",
		Lookup: func(ctx context.Context) (bool, string, error) {
			if !ownerRead {
				return false, "", nil
			}
			return owner != nil, owner.GetConfigNamespace(), ownerErr
		},
	}}
	if dp := priorDataproductID(ctx, plan); dp != "" {
		refs = append(refs, common.Reference{
			Kind: "data product",
			// The server does not check the config namespace of the data
			// product. The check needs only that it exists.
			Lookup: func(ctx context.Context) (bool, string, error) {
				res, err := r.client.Dataproducts().BatchGet(ctx, &dataproductsv2.BatchGetRequest{
					Ids: []string{dp}, ExcludeDefinition: true,
				})
				if err != nil {
					return false, "", err
				}
				_, ok := res.GetDataproducts()[dp]
				return ok, common.Namespace, nil
			},
		})
	}
	if !creating {
		resp.Diagnostics.Append(common.WarnResolverQLForm(ctx, selections(ctx, plan), selections(ctx, state))...)
	}
	resp.Diagnostics.Append(common.WarnEmptySelections(ctx, r.client, selections(ctx, plan))...)
	resp.Diagnostics.Append(common.CheckPlan(ctx, common.PlanCheck{
		RPC:               ownersv1grpc.OwnersService_UpsertOwnership_FullMethodName,
		HasValidateOnly:   true,
		Enabled:           validateOnlyEnabled,
		ConfiguredUnknown: unknown,
		References:        refs,
		Action:            action,
		Send: func(ctx context.Context) error {
			rq, diags := upsertRequest(ctx, plan, etag, true)
			if diags.HasError() {
				// The apply shows the same error.
				return nil
			}
			rq.Id = common.IDOrNew(plan.Id)
			_, err := r.client.Owners().UpsertOwnership(ctx, rq)
			return err
		},
	})...)
}

func (r *ownershipResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gen.Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Id = types.StringValue(common.IDOrNew(plan.Id))
	r.upsert(ctx, &plan, nil, "create the ownership", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ownershipResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state gen.Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	stored, found, err := r.getOwnership(ctx, state.Id.ValueString())
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("update the ownership: cannot read the ownership", err, nil)...)
		return
	}
	if found {
		resp.Diagnostics.Append(r.guard(ctx, common.OpUpdate, stored)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	plan.Id = state.Id
	r.upsert(ctx, &plan, common.Etag(state.Etag), "update the ownership", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// upsert writes m and sets m from the stored ownership.
func (r *ownershipResource) upsert(ctx context.Context, m *gen.Model, etag *string, action string, diags *diag.Diagnostics) {
	rq, d := upsertRequest(ctx, *m, etag, false)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	res, err := r.client.Owners().UpsertOwnership(ctx, rq)
	if err != nil {
		diags.Append(common.Diagnose(action, err, nil)...)
		return
	}
	if res.GetOwnership() == nil {
		diags.AddError("Cannot "+action, "The Coalesce Quality API returned no ownership. Report this bug with the server response.")
		return
	}
	diags.Append(fromAPI(ctx, m, res.GetOwnership())...)
}

func (r *ownershipResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gen.Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The import sets only the id, so a state with no etag comes from an import.
	importing := state.Etag.IsNull()
	o, found, err := r.getOwnership(ctx, state.Id.ValueString())
	if importing && err == nil && !found {
		resp.Diagnostics.AddError("Cannot import the ownership",
			fmt.Sprintf("The ownership %q does not exist. Check the id in the import.", state.Id.ValueString()))
		return
	}
	if common.NotFound(ctx, resp, "read the ownership", err, found, nil) {
		return
	}
	if importing {
		resp.Diagnostics.Append(r.guard(ctx, common.OpImport, o)...)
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

func (r *ownershipResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gen.Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.Id.ValueString()
	stored, found, err := r.getOwnership(ctx, id)
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("delete the ownership: cannot read the ownership", err, nil)...)
		return
	}
	if !found {
		return
	}
	resp.Diagnostics.Append(r.guard(ctx, common.OpDelete, stored)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err = r.client.Owners().DeleteOwnership(ctx, &ownersv1.DeleteOwnershipRequest{
		Id:              id,
		Etag:            common.Etag(state.Etag),
		ConfigNamespace: proto.String(common.Namespace),
	})
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("delete the ownership", err, nil)...)
	}
}

func (r *ownershipResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
