// Package alert holds the quality_alert resource.
package alert

import (
	"context"
	"fmt"

	servicesv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/services/v2"
	templatesv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/templates/v2"
	alertsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/v2"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	gen "github.com/getsynq/terraform-provider-quality/internal/generated/alert"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

var (
	_ resource.ResourceWithConfigure   = (*alertResource)(nil)
	_ resource.ResourceWithImportState = (*alertResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*alertResource)(nil)
)

const kind = "alert"

// kinds are the attributes of the alert kinds. The configuration sets exactly one.
var kinds = []string{"issue_lifecycle", "schema_change", "incident_lifecycle"}

// NewResource returns the quality_alert resource.
func NewResource() resource.Resource {
	return &alertResource{}
}

type alertResource struct {
	client *client.Client
}

func (r *alertResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_alert"
}

func (r *alertResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	s := common.WithNamespacePlan(gen.Schema())
	// The API fixes the kind when it creates an alert. A change of the kind
	// sets an attribute that the state does not have.
	for _, k := range kinds {
		a := s.Attributes[k].(schema.SingleNestedAttribute)
		a.PlanModifiers = append(append([]planmodifier.Object(nil), a.PlanModifiers...),
			objectplanmodifier.RequiresReplaceIf(kindChanged,
				"A change of the alert kind replaces the alert.", "A change of the alert kind replaces the alert."))
		s.Attributes[k] = a
	}
	s.Description += "\n\nThe `fqn` identifies the alert. A change of `fqn`, of the alert kind or of the `owner` " +
		"replaces the alert. If an alert with the `fqn` exists, the create fails: import the alert with its `fqn`. " +
		"If the configuration does not set `is_disabled`, the provider keeps the stored value, so a person can " +
		"pause the alert in the app."
	resp.Schema = s
}

func kindChanged(_ context.Context, req planmodifier.ObjectRequest, resp *objectplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = req.StateValue.IsNull() && !req.PlanValue.IsNull()
}

func (r *alertResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("The quality_alert resource expects *client.Client, got %T. Report this bug.", req.ProviderData))
		return
	}
	r.client = c
}

// upsertRequest builds the upsert of m. etag is the etag of the last read, or
// nil on create.
func upsertRequest(ctx context.Context, m gen.Model, etag *string) (*servicesv2.UpsertRequest, diag.Diagnostics) {
	req, diags := m.ToProto(ctx)
	if diags.HasError() {
		return nil, diags
	}
	req.Etag = etag
	req.ConfigNamespace = proto.String(common.Namespace)
	return req, diags
}

// getAlert reads the alert with the fqn. found is false if it does not exist.
func (r *alertResource) getAlert(ctx context.Context, fqn string) (*alertsv2.Alert, bool, error) {
	id := &servicesv2.AlertIdentifier{}
	id.SetFqn(fqn)
	res, err := r.client.Alerts().BatchGet(ctx, &servicesv2.BatchGetRequest{Identifiers: []*servicesv2.AlertIdentifier{id}})
	if err != nil {
		return nil, false, err
	}
	a, ok := res.GetAlerts()[fqn]
	return a, ok && a != nil, nil
}

// guard is the namespace guard of AGENTS.md § One tool for each object. An
// alert has no source. Its config namespace can be set to "": a deploy with
// no namespace manages that alert. Only an unset namespace is free.
func guard(op common.Operation, a *alertsv2.Alert) diag.Diagnostics {
	if a.HasConfigNamespace() && a.GetConfigNamespace() == "" {
		var diags diag.Diagnostics
		diags.AddError(fmt.Sprintf("Cannot %s the alert: another tool manages it", op),
			fmt.Sprintf("The alert %q has an empty config namespace. A configuration-as-code deploy that "+
				"declares no namespace manages it, so the provider does not %s it. Decide which tool manages "+
				"the alert. To stop managing it with OpenTofu, run `tofu state rm` with the resource address "+
				"and remove the resource from the configuration. Nothing is deleted.", a.GetFqn(), op))
		return diags
	}
	return common.CheckOwnership(op, kind, a.GetFqn(), a.GetConfigNamespace(), "")
}

// fromAPI writes the stored alert into m.
func fromAPI(ctx context.Context, m *gen.Model, a *alertsv2.Alert) diag.Diagnostics {
	a = proto.CloneOf(a)
	keepUnnamedBlocks(ctx, *m, a.GetTemplate())
	prior := m.ConfigNamespace
	diags := m.FromProto(ctx, a)
	m.Id = types.StringValue(a.GetFqn())
	if a.HasConfigNamespace() {
		m.ConfigNamespace = types.StringValue(a.GetConfigNamespace())
	} else {
		m.ConfigNamespace = common.ReadNamespace(prior, "")
	}
	return diags
}

// keepUnnamedBlocks clears the name of each stored template block that has no
// name in m at the same position and the same content. The server names a
// block that a write sends without a name, and the plan must converge.
func keepUnnamedBlocks(ctx context.Context, m gen.Model, stored *templatesv2.AlertTemplate) {
	if stored == nil || !stored.HasStructured() || m.Template.IsNull() || m.Template.IsUnknown() {
		return
	}
	var t gen.AlertTemplateModel
	if diags := m.Template.As(ctx, &t, basetypes.ObjectAsOptions{}); diags.HasError() {
		return
	}
	prior, diags := t.ToProto(ctx, path.Root("template"))
	if diags.HasError() || !prior.HasStructured() {
		return
	}
	clear := func(blocks, priorBlocks []*templatesv2.TemplateBlock) {
		for i, b := range blocks {
			if i < len(priorBlocks) && !priorBlocks[i].HasName() && priorBlocks[i].GetContent() == b.GetContent() {
				b.ClearName()
			}
		}
	}
	clear(stored.GetStructured().GetSummary(), prior.GetStructured().GetSummary())
	clear(stored.GetStructured().GetIssueDetails(), prior.GetStructured().GetIssueDetails())
}

// selections returns the known resolver_ql of the trigger of m.
func selections(ctx context.Context, m gen.Model) []common.Selection {
	var out []common.Selection
	add := func(name string, obj types.Object, trigger func() (types.Object, bool)) {
		if obj.IsNull() || obj.IsUnknown() {
			return
		}
		t, ok := trigger()
		if !ok || t.IsNull() || t.IsUnknown() {
			return
		}
		var tm gen.TriggerModel
		if diags := t.As(ctx, &tm, basetypes.ObjectAsOptions{}); diags.HasError() {
			return
		}
		if tm.ResolverQl.IsNull() || tm.ResolverQl.IsUnknown() {
			return
		}
		out = append(out, common.Selection{
			Path: path.Root(name).AtName("trigger").AtName("resolver_ql"),
			Text: tm.ResolverQl.ValueString(),
		})
	}
	add("issue_lifecycle", m.IssueLifecycle, func() (types.Object, bool) {
		var k gen.IssueLifecycleAlertModel
		if diags := m.IssueLifecycle.As(ctx, &k, basetypes.ObjectAsOptions{}); diags.HasError() {
			return types.Object{}, false
		}
		return k.Trigger, true
	})
	add("schema_change", m.SchemaChange, func() (types.Object, bool) {
		var k gen.SchemaChangeAlertModel
		if diags := m.SchemaChange.As(ctx, &k, basetypes.ObjectAsOptions{}); diags.HasError() {
			return types.Object{}, false
		}
		return k.Trigger, true
	})
	return out
}

func (r *alertResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return
	}
	if !req.State.Raw.IsNull() {
		changed, diags := common.UpdatePlanned(ctx, req, resp)
		resp.Diagnostics.Append(diags...)
		if !changed || diags.HasError() {
			return
		}
	}
	var plan gen.Model
	resp.Diagnostics.Append(resp.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(common.WarnEmptySelections(ctx, r.client, selections(ctx, plan))...)
	// UpsertRequest has no validate_only yet (PLAN.md A5), so there is no
	// plan check: the API rule errors show at apply.
}

func (r *alertResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gen.Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// An upsert of an fqn that exists writes over that alert. Without this
	// read, a create adopts an alert of the app by accident.
	fqn := plan.Fqn.ValueString()
	_, found, err := r.getAlert(ctx, fqn)
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("create the alert: cannot read the alerts", err, nil)...)
		return
	}
	if found {
		resp.Diagnostics.AddAttributeError(path.Root("fqn"), "Cannot create the alert: the fqn exists",
			fmt.Sprintf("An alert with the fqn %q exists. To manage it with OpenTofu, import it with an "+
				"`import` block or `tofu import`, with the fqn as the id. Or set another fqn.", fqn))
		return
	}
	r.upsert(ctx, &plan, nil, "create the alert", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *alertResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state gen.Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	stored, found, err := r.getAlert(ctx, state.Id.ValueString())
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("update the alert: cannot read the alert", err, nil)...)
		return
	}
	if found {
		resp.Diagnostics.Append(guard(common.OpUpdate, stored)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	r.upsert(ctx, &plan, common.Etag(state.Etag), "update the alert", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// upsert writes m and sets m from the stored alert.
func (r *alertResource) upsert(ctx context.Context, m *gen.Model, etag *string, action string, diags *diag.Diagnostics) {
	rq, d := upsertRequest(ctx, *m, etag)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	res, err := r.client.Alerts().Upsert(ctx, rq)
	if err != nil {
		diags.Append(common.Diagnose(action, err, nil)...)
		return
	}
	if res.GetAlert() == nil {
		diags.AddError("Cannot "+action, "The Coalesce Quality API returned no alert. Report this bug with the server response.")
		return
	}
	diags.Append(fromAPI(ctx, m, res.GetAlert())...)
}

func (r *alertResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gen.Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The import sets only the id, so a state with no etag comes from an import.
	importing := state.Etag.IsNull()
	a, found, err := r.getAlert(ctx, state.Id.ValueString())
	if importing && err == nil && !found {
		resp.Diagnostics.AddError("Cannot import the alert",
			fmt.Sprintf("No alert has the fqn %q. Check the id in the import: it is the fqn of the alert.", state.Id.ValueString()))
		return
	}
	if common.NotFound(ctx, resp, "read the alert", err, found, nil) {
		return
	}
	if importing {
		resp.Diagnostics.Append(guard(common.OpImport, a)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	resp.Diagnostics.Append(fromAPI(ctx, &state, a)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *alertResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gen.Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	fqn := state.Id.ValueString()
	stored, found, err := r.getAlert(ctx, fqn)
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("delete the alert: cannot read the alert", err, nil)...)
		return
	}
	if !found {
		return
	}
	resp.Diagnostics.Append(guard(common.OpDelete, stored)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := &servicesv2.AlertIdentifier{}
	id.SetFqn(fqn)
	_, err = r.client.Alerts().Delete(ctx, &servicesv2.DeleteRequest{
		Identifier: id,
		Etag:       common.Etag(state.Etag),
	})
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("delete the alert", err, nil)...)
	}
}

func (r *alertResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
