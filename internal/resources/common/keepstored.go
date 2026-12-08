package common

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// KeepStored returns the plan modifier of an attribute that the API keeps if
// a write omits it. If the configuration does not set the attribute, the plan
// keeps the stored value, also a null value. If the object that contains the
// attribute is new, the plan stays unknown, and the write gives the value.
//
// UseStateForUnknown also keeps a stored null for a new object, and then the
// value of the write does not match the plan. UseNonNullStateForUnknown plans
// a stored null as unknown on every plan, so the plan never converges.
func KeepStored() KeepStoredModifier {
	return KeepStoredModifier{}
}

// KeepStoredModifier is the modifier of KeepStored. It is a plan modifier for
// each attribute type.
type KeepStoredModifier struct{}

var (
	_ planmodifier.String  = KeepStoredModifier{}
	_ planmodifier.Bool    = KeepStoredModifier{}
	_ planmodifier.Int64   = KeepStoredModifier{}
	_ planmodifier.Float64 = KeepStoredModifier{}
	_ planmodifier.List    = KeepStoredModifier{}
	_ planmodifier.Map     = KeepStoredModifier{}
	_ planmodifier.Object  = KeepStoredModifier{}
)

func (KeepStoredModifier) Description(context.Context) string {
	return "If the configuration does not set the value, the plan keeps the stored value."
}

func (m KeepStoredModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

// keep tells if the plan takes the stored value.
func keep(ctx context.Context, state tfsdk.State, p path.Path, plan, config attr.Value) bool {
	if state.Raw.IsNull() || !plan.IsUnknown() || config.IsUnknown() {
		return false
	}
	// The objects above the attribute must be in the state. An attribute at
	// the top has no object above it.
	for parent := p.ParentPath(); len(parent.Steps()) > 0; parent = parent.ParentPath() {
		var obj types.Object
		if d := state.GetAttribute(ctx, parent, &obj); d.HasError() || obj.IsNull() || obj.IsUnknown() {
			return false
		}
	}
	return true
}

func (KeepStoredModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if keep(ctx, req.State, req.Path, req.PlanValue, req.ConfigValue) {
		resp.PlanValue = req.StateValue
	}
}

func (KeepStoredModifier) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if keep(ctx, req.State, req.Path, req.PlanValue, req.ConfigValue) {
		resp.PlanValue = req.StateValue
	}
}

func (KeepStoredModifier) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if keep(ctx, req.State, req.Path, req.PlanValue, req.ConfigValue) {
		resp.PlanValue = req.StateValue
	}
}

func (KeepStoredModifier) PlanModifyFloat64(ctx context.Context, req planmodifier.Float64Request, resp *planmodifier.Float64Response) {
	if keep(ctx, req.State, req.Path, req.PlanValue, req.ConfigValue) {
		resp.PlanValue = req.StateValue
	}
}

func (KeepStoredModifier) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if keep(ctx, req.State, req.Path, req.PlanValue, req.ConfigValue) {
		resp.PlanValue = req.StateValue
	}
}

func (KeepStoredModifier) PlanModifyMap(ctx context.Context, req planmodifier.MapRequest, resp *planmodifier.MapResponse) {
	if keep(ctx, req.State, req.Path, req.PlanValue, req.ConfigValue) {
		resp.PlanValue = req.StateValue
	}
}

func (KeepStoredModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if keep(ctx, req.State, req.Path, req.PlanValue, req.ConfigValue) {
		resp.PlanValue = req.StateValue
	}
}
