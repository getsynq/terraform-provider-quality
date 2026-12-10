// Package dataproduct holds the quality_data_product resource.
package dataproduct

import (
	"context"
	"fmt"
	"strings"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/dataproducts/v2/dataproductsv2grpc"
	dataproductsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/dataproducts/v2"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	gen "github.com/getsynq/terraform-provider-quality/internal/generated/dataproduct"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

var (
	_ resource.ResourceWithConfigure   = (*dataproductResource)(nil)
	_ resource.ResourceWithImportState = (*dataproductResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*dataproductResource)(nil)
)

const kind = "data product"

// validateOnlyEnabled tells if the plan check can send validate_only. Nil
// means client.ValidateOnlyEnabled. Tests set it.
var validateOnlyEnabled func(rpc string) bool

// NewResource returns the quality_data_product resource.
func NewResource() resource.Resource {
	return &dataproductResource{}
}

type dataproductResource struct {
	client *client.Client
}

func (r *dataproductResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_data_product"
}

func (r *dataproductResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = common.WithNamespacePlan(gen.Schema())
	resp.Schema.Description = "A data product is a named, owned group of assets that share a purpose. " +
		"It has a membership definition, a priority and an optional folder.\n\n" +
		"To import a data product, use its `id`. The provider does not change a data product that an integration syncs. " +
		"To take over a data product that another tool manages, set `expected_config_namespace`.\n\n" +
		"The provider compares `definition` by content: the order of the parts does not matter, and two `query` " +
		"parts are equal if their canonical texts are equal. " +
		"If the configuration does not set `definition` or `priority`, the provider keeps the stored value. " +
		"If it does not set `description` or `folder`, the provider clears that value."
}

func (r *dataproductResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("The quality_data_product resource expects *client.Client, got %T. Report this bug.", req.ProviderData))
		return
	}
	r.client = c
}

const entityPrefix = "dataproduct-"

// upsertRequest builds the upsert of m. etag is the etag of the last read, or
// nil on create. stored is the config namespace of the last read.
func upsertRequest(ctx context.Context, m gen.Model, etag *string, stored string, validateOnly bool) (*dataproductsv2.UpsertRequest, diag.Diagnostics) {
	req, diags := m.ToProto(ctx)
	if diags.HasError() {
		return nil, diags
	}
	// The API keeps an omitted field. A description or a folder that the
	// configuration does not set is cleared, so that the plan converges.
	if m.Description.IsNull() {
		req.Description = proto.String("")
	}
	if m.Folder.IsNull() {
		req.Folder = proto.String("")
	}
	req.Etag = etag
	req.ConfigNamespace = proto.String(common.Namespace)
	req.ExpectedConfigNamespace = common.ExpectedNamespace(stored)
	req.ValidateOnly = validateOnly
	return req, diags
}

// get reads the data product. found is false if it does not exist.
func (r *dataproductResource) get(ctx context.Context, id string) (*dataproductsv2.Dataproduct, bool, error) {
	res, err := r.client.Dataproducts().BatchGet(ctx, &dataproductsv2.BatchGetRequest{Ids: []string{id}})
	if err != nil {
		return nil, false, err
	}
	if d, ok := res.GetDataproducts()[id]; ok && d != nil {
		return d, true, nil
	}
	// The map key can be the bare id of a request in the entity form.
	bare := strings.TrimPrefix(id, entityPrefix)
	for _, d := range res.GetDataproducts() {
		if d != nil && d.GetId() == bare {
			return d, true, nil
		}
	}
	return nil, false, nil
}

// fromAPI writes the stored data product into m. A value of m that means the
// same as the stored value stays, so that the plan converges:
//
//   - a definition with the same pinned entity ids and the same query parts,
//     in another order or in another text form;
//   - an empty description or folder, which the read gives as null.
func fromAPI(ctx context.Context, m *gen.Model, d *dataproductsv2.Dataproduct) diag.Diagnostics {
	prior := *m
	diags := m.FromProto(ctx, d)
	if diags.HasError() {
		return diags
	}
	m.ConfigNamespace = common.ReadNamespace(prior.ConfigNamespace, d.GetConfigNamespace())
	m.Description = keepEmpty(prior.Description, m.Description)
	m.Folder = keepEmpty(prior.Folder, m.Folder)
	if !prior.Definition.IsNull() && !prior.Definition.IsUnknown() {
		same, d := SameDefinition(ctx, prior.Definition, m.Definition)
		diags.Append(d...)
		if same {
			m.Definition = prior.Definition
		}
	}
	return diags
}

// keepEmpty returns prior if it is "" and the read gave null.
func keepEmpty(prior, read types.String) types.String {
	if read.IsNull() && !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() == "" {
		return prior
	}
	return read
}

// definitionContent is the content of a definition that the comparison uses:
// the set of the pinned entity ids and the texts of the query parts. The part
// ids are not in it.
type definitionContent struct {
	entityIDs map[string]bool
	queries   []string
}

func content(ctx context.Context, v types.Object) (definitionContent, bool, diag.Diagnostics) {
	c := definitionContent{entityIDs: map[string]bool{}}
	if v.IsUnknown() {
		return c, false, nil
	}
	if v.IsNull() {
		return c, true, nil
	}
	var def gen.DataproductDefinitionModel
	diags := v.As(ctx, &def, basetypes.ObjectAsOptions{})
	if diags.HasError() || def.Parts.IsUnknown() {
		return c, false, diags
	}
	var parts []gen.DataproductDefinitionPartModel
	if !def.Parts.IsNull() {
		diags.Append(def.Parts.ElementsAs(ctx, &parts, false)...)
		if diags.HasError() {
			return c, false, diags
		}
	}
	for _, p := range parts {
		switch {
		case p.EntityId.IsUnknown() || p.Query.IsUnknown():
			return c, false, diags
		case !p.EntityId.IsNull():
			c.entityIDs[p.EntityId.ValueString()] = true
		case !p.Query.IsNull():
			var q gen.DataproductQueryModel
			diags.Append(p.Query.As(ctx, &q, basetypes.ObjectAsOptions{})...)
			if diags.HasError() || q.ResolverQl.IsUnknown() {
				return c, false, diags
			}
			c.queries = append(c.queries, q.ResolverQl.ValueString())
		}
	}
	return c, true, diags
}

// SameDefinition tells if two definitions select the same assets. The pinned
// parts compare as a set of entity ids. The query parts compare as a list in
// any order, each text in its canonical form (common.ResolverQLEqual). The
// order of the parts and the part ids have no effect. A null definition is a
// definition with no parts. An unknown value is never the same.
func SameDefinition(ctx context.Context, a, b types.Object) (bool, diag.Diagnostics) {
	ca, okA, diags := content(ctx, a)
	cb, okB, d := content(ctx, b)
	diags.Append(d...)
	if !okA || !okB || len(ca.entityIDs) != len(cb.entityIDs) || len(ca.queries) != len(cb.queries) {
		return false, diags
	}
	for id := range ca.entityIDs {
		if !cb.entityIDs[id] {
			return false, diags
		}
	}
	used := make([]bool, len(cb.queries))
	for _, qa := range ca.queries {
		found := false
		for i, qb := range cb.queries {
			if !used[i] && common.ResolverQLEqual(ctx, qa, qb) {
				used[i], found = true, true
				break
			}
		}
		if !found {
			return false, diags
		}
	}
	return true, diags
}

// selections returns the known resolver_ql of each query part of the
// definition of m.
func selections(ctx context.Context, m gen.Model) []common.Selection {
	if m.Definition.IsNull() || m.Definition.IsUnknown() {
		return nil
	}
	var def gen.DataproductDefinitionModel
	if diags := m.Definition.As(ctx, &def, basetypes.ObjectAsOptions{}); diags.HasError() || def.Parts.IsNull() || def.Parts.IsUnknown() {
		return nil
	}
	var parts []gen.DataproductDefinitionPartModel
	if diags := def.Parts.ElementsAs(ctx, &parts, false); diags.HasError() {
		return nil
	}
	var out []common.Selection
	for i, p := range parts {
		if p.Query.IsNull() || p.Query.IsUnknown() {
			continue
		}
		var q gen.DataproductQueryModel
		if diags := p.Query.As(ctx, &q, basetypes.ObjectAsOptions{}); diags.HasError() {
			continue
		}
		if q.ResolverQl.IsNull() || q.ResolverQl.IsUnknown() {
			continue
		}
		out = append(out, common.Selection{
			Path: path.Root("definition").AtName("parts").AtListIndex(i).AtName("query").AtName("resolver_ql"),
			Text: q.ResolverQl.ValueString(),
		})
	}
	return out
}

// guard runs the namespace guard. expected is the expected_config_namespace of
// the plan.
func guard(op common.Operation, d *dataproductsv2.Dataproduct, expected types.String) diag.Diagnostics {
	return common.CheckOwnership(op, kind, d.GetId(), d.GetConfigNamespace(), d.GetSource().String(), common.StringValue(expected))
}

func (r *dataproductResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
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
		if d := common.CheckPlannedUpdate("data product", state.Id.ValueString(), state.ConfigNamespace, plan.ExpectedConfigNamespace); d.HasError() {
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
	action := "update the data product"
	if creating {
		action = "create the data product"
	}
	if !creating {
		resp.Diagnostics.Append(common.WarnResolverQLForm(ctx, selections(ctx, plan), selections(ctx, state))...)
	}
	resp.Diagnostics.Append(common.WarnEmptySelections(ctx, r.client, selections(ctx, plan))...)
	// Upsert carries the definition, so the check covers all attributes.
	resp.Diagnostics.Append(common.CheckPlan(ctx, common.PlanCheck{
		RPC:               dataproductsv2grpc.DataproductsService_Upsert_FullMethodName,
		HasValidateOnly:   true,
		Enabled:           validateOnlyEnabled,
		ConfiguredUnknown: unknown,
		Action:            action,
		Send: func(ctx context.Context) error {
			rq, diags := upsertRequest(ctx, plan, etag, common.StringValue(state.ConfigNamespace), true)
			if diags.HasError() {
				// The apply shows the same error.
				return nil
			}
			rq.Id = common.IDOrNew(plan.Id)
			_, err := r.client.Dataproducts().Upsert(ctx, rq)
			return err
		},
	})...)
}

func (r *dataproductResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gen.Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Id = types.StringValue(common.IDOrNew(plan.Id))
	r.upsert(ctx, &plan, nil, "", "create the data product", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *dataproductResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state gen.Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	stored, found, err := r.get(ctx, state.Id.ValueString())
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("update the data product: cannot read the data product", err, nil)...)
		return
	}
	if found {
		resp.Diagnostics.Append(guard(common.OpUpdate, stored, plan.ExpectedConfigNamespace)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	plan.Id = state.Id
	r.upsert(ctx, &plan, common.Etag(state.Etag), stored.GetConfigNamespace(), "update the data product", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// upsert writes m and sets m from the stored data product. stored is the
// config namespace of the last read.
func (r *dataproductResource) upsert(ctx context.Context, m *gen.Model, etag *string, stored, action string, diags *diag.Diagnostics) {
	rq, d := upsertRequest(ctx, *m, etag, stored, false)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	res, err := r.client.Dataproducts().Upsert(ctx, rq)
	if err != nil {
		diags.Append(common.Diagnose(action, err, nil)...)
		return
	}
	if res.GetDataproduct() == nil {
		diags.AddError("Cannot "+action, "The Coalesce Quality API returned no data product. Report this bug with the server response.")
		return
	}
	diags.Append(fromAPI(ctx, m, res.GetDataproduct())...)
}

func (r *dataproductResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gen.Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The import sets only the id, so a state with no etag comes from an import.
	importing := state.Etag.IsNull()
	d, found, err := r.get(ctx, state.Id.ValueString())
	if importing && err == nil && !found {
		resp.Diagnostics.AddError("Cannot import the data product",
			fmt.Sprintf("The data product %q does not exist. Check the id in the import.", state.Id.ValueString()))
		return
	}
	if common.NotFound(ctx, resp, "read the data product", err, found, nil) {
		return
	}
	if importing {
		resp.Diagnostics.Append(guard(common.OpImport, d, types.StringNull())...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	resp.Diagnostics.Append(fromAPI(ctx, &state, d)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *dataproductResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gen.Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.Id.ValueString()
	stored, found, err := r.get(ctx, id)
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("delete the data product: cannot read the data product", err, nil)...)
		return
	}
	if !found {
		return
	}
	resp.Diagnostics.Append(guard(common.OpDelete, stored, types.StringNull())...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err = r.client.Dataproducts().Delete(ctx, &dataproductsv2.DeleteRequest{
		Id:              id,
		Etag:            common.Etag(state.Etag),
		ConfigNamespace: proto.String(common.Namespace),
	})
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("delete the data product", err, nil)...)
	}
}

func (r *dataproductResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
