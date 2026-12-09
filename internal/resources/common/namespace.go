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
// value, or "" if the object has no source field (an alert).
//
// The guard refuses an import, update or delete of an object that another
// config namespace owns. An empty namespace or Namespace passes: an import
// adopts an object without a namespace. The guard also refuses an import or an
// update of an object whose source is not SourceDefault.
func CheckOwnership(op Operation, kind, id, namespace, source string) diag.Diagnostics {
	var diags diag.Diagnostics
	if namespace != "" && namespace != Namespace {
		detail := fmt.Sprintf("The %s %q has the config namespace %q. Another tool manages it, "+
			"so the provider does not %s it.\n\n", kind, id, namespace, op)
		switch op {
		case OpImport:
			detail += fmt.Sprintf("The provider cannot take an object over from another tool. To manage it "+
				"with OpenTofu, create a new object with OpenTofu and delete this one with the tool that uses "+
				"the config namespace %q. Or remove the import block and the resource from the configuration.", namespace)
		default:
			detail += fmt.Sprintf("The tool that uses the config namespace %q took the object after the provider "+
				"managed it. Decide which tool manages it. To stop managing it with OpenTofu, "+
				"run `tofu state rm` with the resource address and remove the resource from the configuration. "+
				"Nothing is deleted.", namespace)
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
func CheckPlannedUpdate(kind, id string, namespace types.String) diag.Diagnostics {
	if namespace.IsNull() || namespace.IsUnknown() {
		return nil
	}
	return CheckOwnership(OpUpdate, kind, id, namespace.ValueString(), "")
}
