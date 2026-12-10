package common

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Namespace is the config namespace that the provider sends on every write.
const Namespace = "opentofu"

// SourceDefault is the source enum value of an object that a person or an API
// client made in Coalesce Quality. Only such an object can be imported or
// updated.
const SourceDefault = "SOURCE_SYNQ"

// Operation is the action that the namespace guard checks.
type Operation string

const (
	OpImport Operation = "import"
	OpUpdate Operation = "update"
	OpDelete Operation = "delete"
)

// CheckOwnership is the guard of AGENTS.md § One tool for each object.
//
// kind is the object kind for the message, for example "owner". namespace is
// the stored config namespace. source is the name of the stored source enum
// value, or "" if the object has no source field (an alert). expected is the
// expected_config_namespace of the configuration, "" if it does not set one.
//
// The guard refuses an update or a delete of an object that another config
// namespace owns. An update passes if expected equals that namespace: the
// update takes the object over. An import passes, so that the plan can show
// the take over or the error of CheckPlannedUpdate. An empty namespace or
// Namespace passes: an import adopts an object without a namespace. The guard
// also refuses an import or an update of an object whose source is not
// SourceDefault.
func CheckOwnership(op Operation, kind, id, namespace, source, expected string) diag.Diagnostics {
	var diags diag.Diagnostics
	if Foreign(namespace) && op != OpImport && (op == OpDelete || expected != namespace) {
		detail := fmt.Sprintf("The %s %q has the config namespace %q. Another tool manages it, "+
			"so the provider does not %s it.\n\n", kind, id, namespace, op)
		switch {
		case op == OpDelete:
			detail += fmt.Sprintf("To stop managing it with OpenTofu, run `tofu state rm` with the resource address "+
				"and remove the resource from the configuration. Nothing is deleted. To delete it, take it over "+
				"first: set `expected_config_namespace = %q` and apply.", namespace)
		case expected != "":
			detail += fmt.Sprintf("The configuration sets `expected_config_namespace = %q`, but the stored "+
				"namespace is %q. Check which tool manages the object now.", expected, namespace)
		default:
			detail += fmt.Sprintf("To take it over, set `expected_config_namespace = %q` in the resource. "+
				"The apply then moves the %s to the config namespace %q. It keeps its id and history. "+
				"After the apply, remove the %s from the configuration of the other tool. "+
				"To leave it to the other tool, run `tofu state rm` with the resource address, or remove "+
				"the import block, and remove the resource from the configuration. Nothing is deleted.",
				namespace, kind, Namespace, kind)
		}
		diags.AddError(fmt.Sprintf("Cannot %s the %s: another tool manages it", op, kind), detail)
		return diags
	}
	if source != "" && source != SourceDefault && op != OpDelete {
		diags.AddError(fmt.Sprintf("Cannot %s the %s: it comes from an integration", op, kind),
			fmt.Sprintf("The %s %q has the source %s. An integration syncs it into Coalesce Quality, "+
				"so the provider does not %s it. Change it in the system that it comes from. "+
				"To stop managing it with OpenTofu, run `tofu state rm` with the resource address "+
				"and remove the resource from the configuration.", kind, id, source, op))
	}
	return diags
}

// Foreign tells if another tool manages an object with the stored config
// namespace namespace.
func Foreign(namespace string) bool {
	return namespace != "" && namespace != Namespace
}

// ExpectedNamespace is the expected_config_namespace of a write. stored is the
// namespace of the last read. The write sends it only for a take over, so a
// configuration can keep expected_config_namespace after the take over.
func ExpectedNamespace(stored string) *string {
	if !Foreign(stored) {
		return nil
	}
	return &stored
}

// StringValue is the value of s, "" if it is null or unknown.
func StringValue(s types.String) string {
	if s.IsNull() || s.IsUnknown() {
		return ""
	}
	return s.ValueString()
}

// NamespacePlanModifier returns the plan modifier of the computed
// config_namespace attribute. It always plans Namespace. So the plan after the
// import of an object without a namespace shows one update, and the plan of a
// managed object shows no change.
func NamespacePlanModifier() planmodifier.String {
	return namespaceModifier{}
}

type namespaceModifier struct{}

func (namespaceModifier) Description(context.Context) string {
	return "Always plans the config namespace \"" + Namespace + "\"."
}

func (m namespaceModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (namespaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	resp.PlanValue = types.StringValue(Namespace)
}

// WithNamespacePlan adds NamespacePlanModifier to the computed config_namespace
// attribute of a generated schema. It panics if the schema has no such string
// attribute, as that is a bug in tfschema.yaml.
func WithNamespacePlan(s schema.Schema) schema.Schema {
	a, ok := s.Attributes["config_namespace"].(schema.StringAttribute)
	if !ok {
		panic("the schema has no config_namespace string attribute")
	}
	a.PlanModifiers = append(append([]planmodifier.String(nil), a.PlanModifiers...), NamespacePlanModifier())
	a.Description += "\n\nThe provider always writes `" + Namespace + "`. If you import an object that has " +
		"no config namespace, the next plan shows one update that sets it."
	s.Attributes["config_namespace"] = a
	return s
}

// ReadNamespace gives the config_namespace attribute after a read. stored is
// the namespace that the read returned, "" if the object has none.
//
// If stored is set, it is the value. If not, prior stays: null after an import,
// so that the plan shows the adoption, and Namespace after a write to a server
// that does not store namespaces yet, so that the plan converges.
func ReadNamespace(prior types.String, stored string) types.String {
	if stored != "" {
		return types.StringValue(stored)
	}
	if prior.IsUnknown() {
		return types.StringNull()
	}
	return prior
}

// CheckPlannedUpdate is the namespace guard of a planned update. namespace is
// the config_namespace of the refreshed state. The plan then shows the error
// of CheckOwnership, before the validate_only check sends the request and the
// server refuses it with a message that does not tell what to do. A null or
// unknown namespace passes. The update itself reads the object again.
//
// expected is the expected_config_namespace of the plan.
func CheckPlannedUpdate(kind, id string, namespace, expected types.String) diag.Diagnostics {
	if namespace.IsNull() || namespace.IsUnknown() {
		return nil
	}
	return CheckOwnership(OpUpdate, kind, id, namespace.ValueString(), "", StringValue(expected))
}
