// Package alert holds the quality_alert resource.
package alert

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/alerts/services/v2/servicesv2grpc"
	servicesv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/services/v2"
	templatesv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/templates/v2"
	alertsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/v2"
	"github.com/hashicorp/terraform-plugin-framework/attr"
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

// validateOnlyEnabled tells if the plan check can send validate_only. Nil
// means client.ValidateOnlyEnabled. Tests set it.
var validateOnlyEnabled func(rpc string) bool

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
	s.Description = "An alert sends notifications to Slack, Microsoft Teams, email, a webhook or an owner. " +
		"Set exactly one kind: `issue_lifecycle` for issues on the selected assets, `schema_change` for " +
		"schema changes on the selected assets, or `incident_lifecycle` for incident state changes." +
		"\n\nThe `fqn` identifies the alert. Changing `fqn`, the alert kind or the `owner` forces replacement. " +
		"If an alert with the same `fqn` already exists, the create fails, so import that alert with its `fqn` " +
		"instead. To take over an alert that another tool manages, set `expected_config_namespace`. If the configuration does not set `is_disabled`, the provider keeps the stored value, so people " +
		"can pause the alert in the app."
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
// nil on create. stored is the config namespace of the last read, null if the
// alert has none.
func upsertRequest(ctx context.Context, m gen.Model, etag *string, stored types.String, validateOnly bool) (*servicesv2.UpsertRequest, diag.Diagnostics) {
	req, diags := m.ToProto(ctx)
	if diags.HasError() {
		return nil, diags
	}
	req.Etag = etag
	req.ConfigNamespace = proto.String(common.Namespace)
	req.ExpectedConfigNamespace = expectedNamespace(stored)
	req.ValidateOnly = validateOnly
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

// storedNamespace is the config namespace of a, null if a has none. An empty
// namespace is not null: a deploy with no namespace manages that alert.
func storedNamespace(a *alertsv2.Alert) types.String {
	if !a.HasConfigNamespace() {
		return types.StringNull()
	}
	return types.StringValue(a.GetConfigNamespace())
}

// expectedNamespace is the expected_config_namespace of a write. stored is the
// config namespace of the last read. As common.ExpectedNamespace, but an empty
// stored namespace is foreign too.
func expectedNamespace(stored types.String) *string {
	if !stored.IsNull() && !stored.IsUnknown() && stored.ValueString() == "" {
		return proto.String("")
	}
	return common.ExpectedNamespace(common.StringValue(stored))
}

// guard is the namespace guard of AGENTS.md § One tool for each object. An
// alert has no source. Its config namespace can be set to "": a deploy with
// no namespace manages that alert. Only an unset namespace is free. stored is
// the stored config namespace (storedNamespace), and expected is the
// expected_config_namespace of the plan.
func guard(op common.Operation, fqn string, stored, expected types.String) diag.Diagnostics {
	if stored.IsNull() || stored.IsUnknown() {
		return nil
	}
	if stored.ValueString() != "" {
		return common.CheckOwnership(op, kind, fqn, stored.ValueString(), "", common.StringValue(expected))
	}
	// An empty stored namespace. expected must be the empty string, not null.
	if op == common.OpImport || (op == common.OpUpdate && !expected.IsNull() && !expected.IsUnknown() && expected.ValueString() == "") {
		return nil
	}
	detail := fmt.Sprintf("The alert %q has an empty config namespace. A configuration-as-code deploy that "+
		"declares no namespace manages it, so the provider does not %s it.\n\n", fqn, op)
	if op == common.OpDelete {
		detail += "To stop managing it with OpenTofu, run `tofu state rm` with the resource address " +
			"and remove the resource from the configuration. Nothing is deleted. To delete it, take it over " +
			"first: set `expected_config_namespace = \"\"` and apply."
	} else {
		detail += "To take it over, set `expected_config_namespace = \"\"` in the resource. The apply then moves " +
			"the alert to the config namespace \"" + common.Namespace + "\". After the apply, remove the alert from " +
			"the configuration of the other tool. To leave it to the other tool, run `tofu state rm` with the " +
			"resource address, or remove the import block, and remove the resource from the configuration. " +
			"Nothing is deleted."
	}
	var diags diag.Diagnostics
	diags.AddError(fmt.Sprintf("Cannot %s the alert: another tool manages it", op), detail)
	return diags
}

// fromAPI writes the stored alert into m.
func fromAPI(ctx context.Context, m *gen.Model, a *alertsv2.Alert) diag.Diagnostics {
	a = proto.CloneOf(a)
	keepUnnamedBlocks(ctx, *m, a.GetTemplate())
	keepOrder(ctx, *m, a)
	prior := m.ConfigNamespace
	priorTemplate := m.Template
	diags := m.FromProto(ctx, a)
	// The server accepts the template of another kind than an issue alert,
	// ignores it, and reads it back as unset. Keep the configured template,
	// so that the plan converges.
	if !a.HasIssueLifecycle() && !a.HasTemplate() && !priorTemplate.IsUnknown() {
		m.Template = priorTemplate
	}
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

// keepOrder gives the severities and the incident states of a the order of
// m if they have the same values. The server stores them in their enum order,
// and the plan must converge.
func keepOrder(ctx context.Context, m gen.Model, a *alertsv2.Alert) {
	prior, diags := m.ToProto(ctx)
	if diags.HasError() {
		return
	}
	if il := a.GetIssueLifecycle(); il.GetSettings() != nil {
		if want := prior.GetIssueLifecycle().GetSettings().GetSeverities(); sameValues(want, il.GetSettings().GetSeverities()) {
			il.GetSettings().SetSeverities(slices.Clone(want))
		}
	}
	if inc := a.GetIncidentLifecycle(); inc.GetSettings() != nil {
		if want := prior.GetIncidentLifecycle().GetSettings().GetStates(); sameValues(want, inc.GetSettings().GetStates()) {
			inc.GetSettings().SetStates(slices.Clone(want))
		}
	}
}

// sameValues tells if a and b have the same values, in any order.
func sameValues[T cmp.Ordered](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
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
		if d := guard(common.OpUpdate, state.Id.ValueString(), state.ConfigNamespace, plan.ExpectedConfigNamespace); d.HasError() {
			resp.Diagnostics.Append(d...)
			return
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if creating && !plan.Fqn.IsNull() && !plan.Fqn.IsUnknown() {
		// The check of Create, so that the error shows at plan time. A read
		// error shows at apply. The plan of a replace also plans the create
		// while the old alert exists, so an alert of the provider only skips
		// the plan check: Create refuses it if it still exists then.
		if a, found, err := r.getAlert(ctx, plan.Fqn.ValueString()); err == nil && found {
			if a.GetConfigNamespace() != common.Namespace {
				resp.Diagnostics.Append(fqnExists(plan.Fqn.ValueString()))
			}
			return
		}
	}
	if !creating {
		resp.Diagnostics.Append(common.WarnResolverQLForm(ctx, selections(ctx, plan), selections(ctx, state))...)
	}
	resp.Diagnostics.Append(common.WarnEmptySelections(ctx, r.client, selections(ctx, plan))...)
	// A replace deletes the alert first. The check of the update would fail,
	// as the API fixes the kind and the owner.
	if !creating && replaces(ctx, req, resp) {
		return
	}
	unknown, err := common.ConfiguredUnknown(req.Config.Raw, resp.Plan.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Cannot check the plan", err.Error())
		return
	}
	action := "update the alert"
	if creating {
		action = "create the alert"
	}
	resp.Diagnostics.Append(common.CheckPlan(ctx, common.PlanCheck{
		RPC:               servicesv2grpc.AlertsService_Upsert_FullMethodName,
		HasValidateOnly:   true,
		Enabled:           validateOnlyEnabled,
		ConfiguredUnknown: unknown,
		Action:            action,
		Send: func(ctx context.Context) error {
			rq, diags := upsertRequest(ctx, plan, etag, state.ConfigNamespace, true)
			if diags.HasError() {
				// The apply shows the same error.
				return nil
			}
			_, err := r.client.Alerts().Upsert(ctx, rq)
			return err
		},
	})...)
}

// replaces tells if the update plan replaces the alert. The framework does not
// give ModifyPlan the RequiresReplace of the attribute plan modifiers.
func replaces(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) bool {
	changed := func(p path.Path, nullOnly bool) bool {
		var before, after attr.Value
		if req.State.GetAttribute(ctx, p, &before).HasError() || resp.Plan.GetAttribute(ctx, p, &after).HasError() {
			return false
		}
		if nullOnly {
			return before.IsNull() != after.IsNull()
		}
		return !before.Equal(after)
	}
	if changed(path.Root("fqn"), false) {
		return true
	}
	for _, k := range kinds {
		if changed(path.Root(k), true) {
			return true
		}
	}
	return changed(path.Root("issue_lifecycle").AtName("owner"), false) ||
		changed(path.Root("schema_change").AtName("owner"), false)
}

// fqnExists is the error of a create of an fqn that an alert has.
func fqnExists(fqn string) diag.Diagnostic {
	return diag.NewAttributeErrorDiagnostic(path.Root("fqn"), "Cannot create the alert: the fqn exists",
		fmt.Sprintf("An alert with the fqn %q exists. To manage it with OpenTofu, import it with an "+
			"`import` block or `tofu import`, with the fqn as the id. Or set another fqn.", fqn))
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
		resp.Diagnostics.Append(fqnExists(fqn))
		return
	}
	r.upsert(ctx, &plan, nil, types.StringNull(), "create the alert", &resp.Diagnostics)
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
		resp.Diagnostics.Append(guard(common.OpUpdate, stored.GetFqn(), storedNamespace(stored), plan.ExpectedConfigNamespace)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	r.upsert(ctx, &plan, common.Etag(state.Etag), storedNamespace(stored), "update the alert", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// upsert writes m and sets m from the stored alert.
func (r *alertResource) upsert(ctx context.Context, m *gen.Model, etag *string, stored types.String, action string, diags *diag.Diagnostics) {
	rq, d := upsertRequest(ctx, *m, etag, stored, false)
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
		resp.Diagnostics.Append(guard(common.OpImport, a.GetFqn(), storedNamespace(a), types.StringNull())...)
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
	resp.Diagnostics.Append(guard(common.OpDelete, stored.GetFqn(), storedNamespace(stored), types.StringNull())...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := &servicesv2.AlertIdentifier{}
	id.SetFqn(fqn)
	_, err = r.client.Alerts().Delete(ctx, &servicesv2.DeleteRequest{
		Identifier:      id,
		Etag:            common.Etag(state.Etag),
		ConfigNamespace: proto.String(common.Namespace),
	})
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("delete the alert", err, nil)...)
	}
}

func (r *alertResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
