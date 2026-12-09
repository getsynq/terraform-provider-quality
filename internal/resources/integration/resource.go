// Package integration holds the quality_integration resource.
package integration

import (
	"context"
	"fmt"
	"strings"

	integrationsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/integrations/v1"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	gen "github.com/getsynq/terraform-provider-quality/internal/generated/integration"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

var (
	_ resource.ResourceWithConfigure   = (*integrationResource)(nil)
	_ resource.ResourceWithImportState = (*integrationResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*integrationResource)(nil)
)

// NewResource returns the quality_integration resource.
func NewResource() resource.Resource {
	return &integrationResource{}
}

type integrationResource struct {
	client *client.Client
}

func (r *integrationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_integration"
}

func (r *integrationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = gen.Schema()
	resp.Schema.Description = "An integration connects Coalesce Quality to one of your data systems: " +
		"a data warehouse, a database or a transformation tool.\n\n" +
		"Set exactly one type in `config`. Changing the type forces replacement.\n\n" +
		"Each secret is a write-only argument `<field>_wo` with a version number `<field>_wo_version`. " +
		"OpenTofu does not keep the secret in the state or the plan. The provider sends a secret on create, and " +
		"on update only when its `<field>_wo_version` changed. To rotate a secret, set the new value and change " +
		"the version. Write-only arguments need OpenTofu 1.11 or Terraform 1.11.\n\n" +
		"If the configuration does not set an attribute of `config`, the integration keeps the stored value. " +
		"The API does not clear a stored value when an update omits it, so remove the value in the app.\n\n" +
		"To import an integration, use its `id`. The import cannot read the secrets, so the first apply after " +
		"the import sends each configured secret."
}

func (r *integrationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("The quality_integration resource expects *client.Client, got %T. Report this bug.", req.ProviderData))
		return
	}
	r.client = c
}

// pathMapper maps the field path of a violation to its attribute. A secret
// field maps to its `<field>_wo` attribute.
func pathMapper(field string) (path.Path, bool) {
	for _, w := range gen.WriteOnly() {
		names := make([]string, len(w.Fields))
		for i, f := range w.Fields {
			names[i] = string(f)
		}
		if field == strings.Join(names, ".") {
			return w.Value, true
		}
	}
	return common.ParseFieldPath(field)
}

// attributeGetter is a tfsdk.Config, tfsdk.Plan or tfsdk.State.
type attributeGetter interface {
	GetAttribute(ctx context.Context, p path.Path, target any) diag.Diagnostics
}

// setSecrets copies each configured secret into msg. On create (state is nil)
// it copies every secret. On update it copies a secret only if the plan
// changes its version. The API keeps a secret that a request omits.
func setSecrets(ctx context.Context, config tfsdk.Config, plan tfsdk.Plan, state *tfsdk.State, msg proto.Message) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, w := range gen.WriteOnly() {
		var value types.String
		diags.Append(config.GetAttribute(ctx, w.Value, &value)...)
		if diags.HasError() {
			return diags
		}
		if value.IsNull() || value.IsUnknown() {
			continue
		}
		if state != nil {
			var planned, stored types.Int64
			diags.Append(plan.GetAttribute(ctx, w.Version, &planned)...)
			diags.Append(state.GetAttribute(ctx, w.Version, &stored)...)
			if diags.HasError() {
				return diags
			}
			if planned.Equal(stored) {
				continue
			}
		}
		if err := w.SetString(msg, value.ValueString()); err != nil {
			diags.AddAttributeError(w.Value, "Cannot send the secret",
				"The provider cannot put this attribute into the request: "+err.Error()+". Report this bug.")
		}
	}
	return diags
}

// keepVersions copies each `<field>_wo_version` from src to dst. A read gives
// no version, as the API does not know it. It skips a version whose object is
// null in dst.
func keepVersions(ctx context.Context, src attributeGetter, dst *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, w := range gen.WriteOnly() {
		var parent types.Object
		diags.Append(dst.GetAttribute(ctx, w.Version.ParentPath(), &parent)...)
		if diags.HasError() {
			return diags
		}
		if parent.IsNull() || parent.IsUnknown() {
			continue
		}
		var version types.Int64
		diags.Append(src.GetAttribute(ctx, w.Version, &version)...)
		if diags.HasError() {
			return diags
		}
		diags.Append(dst.SetAttribute(ctx, w.Version, version)...)
	}
	return diags
}

// configType returns the name of the set attribute of config, "" if none is
// set, and false if config or one of its types is unknown.
func configType(config types.Object) (string, bool) {
	if config.IsUnknown() {
		return "", false
	}
	if config.IsNull() {
		return "", true
	}
	for name, v := range config.Attributes() {
		if v.IsUnknown() {
			return "", false
		}
		if !v.IsNull() {
			return name, true
		}
	}
	return "", true
}

func (r *integrationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var planned, stored types.Object
	resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root("config"), &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("config"), &stored)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The API refuses a change of the type with FAILED_PRECONDITION.
	plannedType, known := configType(planned)
	storedType, _ := configType(stored)
	if known && plannedType != storedType {
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root("config"))
	}
	changed, diags := common.UpdatePlanned(ctx, req, resp, "outputs")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The framework plans outputs unknown. The server makes new outputs only
	// for a change of the authentication, so other plans keep the stored
	// outputs. Then a resource that reads an output shows no change.
	outputs := types.ObjectUnknown(gen.IntegrationOutputsModel{}.AttrTypes())
	if !changed || !r.newOutputs(ctx, req, resp) {
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("outputs"), &outputs)...)
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("outputs"), outputs)...)
	// The integrations API has no validate_only, so an API rule error shows
	// at apply.
}

// outputSources are the attributes whose change can make the server make new
// outputs: a Snowflake key pair with no keys gets a new key pair, and the
// service account of BigQuery depends on the authentication.
var outputSources = []path.Path{
	path.Root("config").AtName("snowflake").AtName("key_pair"),
	path.Root("config").AtName("bigquery").AtName("authentication"),
	path.Root("config").AtName("bigquery").AtName("impersonated_service_account"),
	path.Root("config").AtName("bigquery").AtName("service_account_key_wo_version"),
}

// newOutputs tells if the plan changes an attribute of outputSources.
func (r *integrationResource) newOutputs(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) bool {
	for _, p := range outputSources {
		var planned, stored attr.Value
		if d := resp.Plan.GetAttribute(ctx, p, &planned); d.HasError() {
			return true
		}
		if d := req.State.GetAttribute(ctx, p, &stored); d.HasError() {
			return true
		}
		if planned == nil || stored == nil || !planned.Equal(stored) {
			return true
		}
	}
	return false
}

// get reads the integration. found is false if it does not exist.
func (r *integrationResource) get(ctx context.Context, id string) (*integrationsv1.Integration, bool, error) {
	res, err := r.client.Integrations().GetIntegration(ctx, integrationsv1.GetIntegrationRequest_builder{IntegrationId: id}.Build())
	if common.IsCode(err, codes.NotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return res.GetIntegration(), res.GetIntegration() != nil, nil
}

// setState writes the stored integration into the state, with the versions
// of src. prior gives the outputs if in has none.
func setState(ctx context.Context, state *tfsdk.State, m gen.Model, in *integrationsv1.Integration, src, prior attributeGetter) diag.Diagnostics {
	diags := m.FromProto(ctx, in)
	if diags.HasError() {
		return diags
	}
	// Only the responses of a create and an update have the outputs, and an
	// update has them only if it made new ones. Otherwise keep the stored
	// value.
	if !hasOutputs(in) && prior != nil {
		var outputs types.Object
		diags.Append(prior.GetAttribute(ctx, path.Root("outputs"), &outputs)...)
		if diags.HasError() {
			return diags
		}
		if !outputs.IsUnknown() && !outputs.IsNull() {
			m.Outputs = outputs
		}
	}
	diags.Append(state.Set(ctx, &m)...)
	if diags.HasError() {
		return diags
	}
	diags.Append(keepVersions(ctx, src, state)...)
	return diags
}

// withOutputs returns updated with the outputs of written, if updated has none.
// Only the response of a write has the outputs. The response of
// EnableIntegration and DisableIntegration does not.
func withOutputs(updated, written *integrationsv1.Integration) *integrationsv1.Integration {
	if updated != nil && !hasOutputs(updated) && hasOutputs(written) {
		updated.SetOutputs(written.GetOutputs())
	}
	return updated
}

func hasOutputs(in *integrationsv1.Integration) bool {
	m := in.GetOutputs().ProtoReflect()
	return m.IsValid() && m.WhichOneof(m.Descriptor().Oneofs().ByName("outputs")) != nil
}

// transportError tells if err can come from a request that the server did
// get and did run.
func transportError(err error) bool {
	return common.IsCode(err, codes.Unavailable) || common.IsCode(err, codes.DeadlineExceeded) ||
		common.IsCode(err, codes.Canceled) || common.IsCode(err, codes.Unknown)
}

// findByTitle returns the ids of the integrations with the title.
func (r *integrationResource) findByTitle(ctx context.Context, title string) ([]string, error) {
	res, err := r.client.Integrations().ListIntegrations(ctx, &integrationsv1.ListIntegrationsRequest{})
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, in := range res.GetIntegrations() {
		if in.GetTitle() == title {
			ids = append(ids, in.GetId())
		}
	}
	return ids, nil
}

// setDisabled calls EnableIntegration or DisableIntegration, and returns the
// integration after the call.
func (r *integrationResource) setDisabled(ctx context.Context, id string, disabled bool) (*integrationsv1.Integration, error) {
	if disabled {
		res, err := r.client.Integrations().DisableIntegration(ctx, integrationsv1.DisableIntegrationRequest_builder{IntegrationId: id}.Build())
		return res.GetIntegration(), err
	}
	res, err := r.client.Integrations().EnableIntegration(ctx, integrationsv1.EnableIntegrationRequest_builder{IntegrationId: id}.Build())
	return res.GetIntegration(), err
}

func (r *integrationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gen.Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	msg, diags := plan.ToProto(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	rq := integrationsv1.CreateIntegrationRequest_builder{Title: msg.GetTitle(), Config: msg.GetConfig()}.Build()
	resp.Diagnostics.Append(setSecrets(ctx, req.Config, req.Plan, nil, rq)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The server makes the id, so a retry of the create can make a second
	// integration. The provider does not retry it.
	res, err := r.client.Integrations().CreateIntegration(ctx, rq)
	if err != nil && transportError(err) {
		ids, lerr := r.findByTitle(ctx, rq.GetTitle())
		if lerr == nil && len(ids) > 0 {
			resp.Diagnostics.AddError("Cannot create the integration",
				fmt.Sprintf("The create request failed with a transport error (%v), but an integration with the title %q exists: %s. "+
					"The request can have made it. Import it with `tofu import` and its id, or delete it in the app, then apply again.",
					err, rq.GetTitle(), strings.Join(ids, ", ")))
			return
		}
	}
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("create the integration", err, pathMapper)...)
		return
	}
	in := res.GetIntegration()
	if in == nil {
		resp.Diagnostics.AddError("Cannot create the integration", "The Coalesce Quality API returned no integration. Report this bug with the server response.")
		return
	}
	if !plan.Disabled.IsNull() && !plan.Disabled.IsUnknown() && plan.Disabled.ValueBool() != in.GetDisabled() {
		updated, err := r.setDisabled(ctx, in.GetId(), plan.Disabled.ValueBool())
		if err != nil {
			// The integration exists. Keep it in the state, so that the next
			// apply changes it and does not create a second one.
			resp.Diagnostics.Append(setState(ctx, &resp.State, plan, in, req.Plan, nil)...)
			resp.Diagnostics.Append(common.Diagnose("change disabled of the integration", err, nil)...)
			return
		}
		in = withOutputs(updated, in)
	}
	resp.Diagnostics.Append(setState(ctx, &resp.State, plan, in, req.Plan, nil)...)
}

func (r *integrationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state gen.Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.Id.ValueString()
	rq, diags := plan.ToProto(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	rq.SetIntegrationId(id)
	rq.Etag = common.Etag(state.Etag)
	resp.Diagnostics.Append(setSecrets(ctx, req.Config, req.Plan, &req.State, rq)...)
	if resp.Diagnostics.HasError() {
		return
	}
	res, err := r.client.Integrations().UpdateIntegration(ctx, rq)
	if err != nil {
		resp.Diagnostics.Append(common.Diagnose("update the integration", err, pathMapper)...)
		return
	}
	in := res.GetIntegration()
	if in == nil {
		resp.Diagnostics.AddError("Cannot update the integration", "The Coalesce Quality API returned no integration. Report this bug with the server response.")
		return
	}
	if !plan.Disabled.IsNull() && !plan.Disabled.IsUnknown() && plan.Disabled.ValueBool() != in.GetDisabled() {
		updated, err := r.setDisabled(ctx, id, plan.Disabled.ValueBool())
		if err != nil {
			resp.Diagnostics.Append(setState(ctx, &resp.State, plan, in, req.Plan, req.State)...)
			resp.Diagnostics.Append(common.Diagnose("change disabled of the integration", err, nil)...)
			return
		}
		in = withOutputs(updated, in)
	}
	resp.Diagnostics.Append(setState(ctx, &resp.State, plan, in, req.Plan, req.State)...)
}

func (r *integrationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gen.Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The import sets only the id, so a state with no etag comes from an import.
	importing := state.Etag.IsNull()
	in, found, err := r.get(ctx, state.Id.ValueString())
	if importing && err == nil && !found {
		resp.Diagnostics.AddError("Cannot import the integration",
			fmt.Sprintf("The integration %q does not exist. Check the id in the import.", state.Id.ValueString()))
		return
	}
	if common.NotFound(ctx, resp, "read the integration", err, found, nil) {
		return
	}
	resp.Diagnostics.Append(setState(ctx, &resp.State, state, in, req.State, req.State)...)
}

func (r *integrationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gen.Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.Integrations().DeleteIntegration(ctx, integrationsv1.DeleteIntegrationRequest_builder{
		IntegrationId: state.Id.ValueString(),
		Etag:          common.Etag(state.Etag),
	}.Build())
	if err = common.IgnoreNotFound(err); err != nil {
		resp.Diagnostics.Append(common.Diagnose("delete the integration", err, nil)...)
	}
}

func (r *integrationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
