package common

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/grpc/codes"

	"github.com/getsynq/terraform-provider-quality/internal/client"
)

// Reference is an object that the request refers to, for example the owner of
// an ownership. Lookup reads it. It returns exists = false if the object does
// not exist, and the stored config namespace if it exists.
type Reference struct {
	// Kind names the object in a warning, for example "owner".
	Kind   string
	Lookup func(ctx context.Context) (exists bool, namespace string, err error)
}

// PlanCheck is the input of CheckPlan.
type PlanCheck struct {
	// RPC is the full gRPC method name of the upsert.
	RPC string
	// HasValidateOnly is true if the request message has a validate_only or
	// dry_run field. If it is false, CheckPlan skips the check.
	HasValidateOnly bool
	// Enabled tells if the RPC can get validate_only. Nil means
	// client.ValidateOnlyEnabled. Tests set it.
	Enabled func(rpc string) bool
	// ConfiguredUnknown is true if an attribute that the configuration sets is
	// unknown. Get it from ConfiguredUnknown.
	ConfiguredUnknown bool
	// References are read before the check. If one does not exist, or has
	// another namespace than Namespace, CheckPlan skips the check: the same
	// plan creates or adopts it.
	References []Reference
	// Send sends the request with validate_only = true.
	Send func(ctx context.Context) error
	// Action says what the request does, for example "create the owner".
	Action string
	// Mapper maps the field paths of the server violations. Nil means
	// DefaultPathMapper.
	Mapper PathMapper
}

// CheckPlan runs the plan check of PLAN.md WP3 item 3. Call it from
// ModifyPlan after SetIDOnCreate, with a request built from the plan.
//
//   - INVALID_ARGUMENT and FAILED_PRECONDITION become errors on the plan.
//   - ABORTED becomes an error that tells the user to refresh.
//   - UNAVAILABLE, DEADLINE_EXCEEDED and UNIMPLEMENTED become a warning, and
//     the plan continues.
//   - Another code becomes an error, because the apply would fail with it too.
func CheckPlan(ctx context.Context, c PlanCheck) diag.Diagnostics {
	var diags diag.Diagnostics
	enabled := c.Enabled
	if enabled == nil {
		enabled = client.ValidateOnlyEnabled
	}
	if !c.HasValidateOnly || !enabled(c.RPC) || c.ConfiguredUnknown || c.Send == nil {
		return diags
	}
	for _, ref := range c.References {
		exists, ns, err := ref.Lookup(ctx)
		if err != nil {
			if IsCode(err, codes.NotFound) {
				return diags
			}
			diags.Append(diagnose(diag.SeverityWarning, "check the configuration with the API: cannot read the "+ref.Kind, err, nil)...)
			return diags
		}
		if !exists || ns != Namespace {
			return diags
		}
	}

	err := c.Send(ctx)
	if err == nil {
		return diags
	}
	switch {
	case IsCode(err, codes.Unavailable), IsCode(err, codes.DeadlineExceeded), IsCode(err, codes.Unimplemented):
		var w diag.Diagnostics
		w.AddWarning("Cannot check the configuration with the API",
			fmt.Sprintf("The plan check of %s failed: %v\n\nThe plan continues. The apply shows an error if the API refuses the configuration.", c.RPC, err))
		return w
	default:
		return Diagnose(c.Action, err, c.Mapper)
	}
}

// ConfiguredUnknown tells if an attribute that the configuration sets is
// unknown in the plan. An unknown in the configuration counts. An unknown in
// the plan counts only if the configuration sets the attribute: a computed
// attribute that is unknown in the plan and null in the configuration does
// not count.
func ConfiguredUnknown(config, plan tftypes.Value) (bool, error) {
	if !config.IsFullyKnown() {
		return true, nil
	}
	found := false
	err := tftypes.Walk(plan, func(p *tftypes.AttributePath, v tftypes.Value) (bool, error) {
		if found {
			return false, nil
		}
		if v.IsKnown() {
			return true, nil
		}
		cv, _, err := tftypes.WalkAttributePath(config, p)
		if err != nil {
			// The configuration does not have the path, or a parent is null:
			// a computed value.
			return false, nil
		}
		if val, ok := cv.(tftypes.Value); ok && !val.IsNull() {
			found = true
		}
		return false, nil
	})
	if err != nil {
		return false, err
	}
	return found, nil
}

// SetIDOnCreate sets the id attribute of a create plan to a random UUID, so
// that the plan check and the apply send the same id. It does nothing on an
// update or a destroy, or if the plan already has a known id.
// It returns the planned id.
func SetIDOnCreate(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) (string, diag.Diagnostics) {
	var diags diag.Diagnostics
	if req.Plan.Raw.IsNull() {
		return "", diags
	}
	var id types.String
	diags.Append(resp.Plan.GetAttribute(ctx, path.Root("id"), &id)...)
	if diags.HasError() {
		return "", diags
	}
	if !req.State.Raw.IsNull() || !id.IsUnknown() {
		return id.ValueString(), diags
	}
	newID := uuid.NewString()
	diags.Append(resp.Plan.SetAttribute(ctx, path.Root("id"), types.StringValue(newID))...)
	return newID, diags
}
