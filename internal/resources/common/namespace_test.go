package common

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestCheckOwnership(t *testing.T) {
	cases := []struct {
		name      string
		op        Operation
		namespace string
		source    string
		expected  string
		wantErr   []string
	}{
		{"unadopted import", OpImport, "", SourceDefault, "", nil},
		{"managed update", OpUpdate, Namespace, SourceDefault, "", nil},
		{"managed update keeps expected", OpUpdate, Namespace, SourceDefault, "synqcli", nil},
		{"managed delete", OpDelete, Namespace, "", "", nil},
		{"no source field", OpUpdate, Namespace, "", "", nil},
		{"other namespace import", OpImport, "synqcli", SourceDefault, "", nil},
		{"other namespace update", OpUpdate, "synqcli", SourceDefault, "", []string{`"synqcli"`, `expected_config_namespace = "synqcli"`, "tofu state rm"}},
		{"take over", OpUpdate, "synqcli", SourceDefault, "synqcli", nil},
		{"take over from the app", OpUpdate, "app", SourceDefault, "app", nil},
		{"take over of another namespace", OpUpdate, "team-b", SourceDefault, "synqcli", []string{`"team-b"`, `expected_config_namespace = "synqcli"`}},
		{"other namespace delete", OpDelete, "synqcli", SourceDefault, "", []string{`"synqcli"`, "delete", "Nothing is deleted"}},
		{"no delete with expected", OpDelete, "synqcli", SourceDefault, "synqcli", []string{`"synqcli"`, "Nothing is deleted"}},
		{"integration import", OpImport, "", "SOURCE_DATAHUB", "", []string{"SOURCE_DATAHUB", "integration"}},
		{"integration update", OpUpdate, Namespace, "SOURCE_DATAHUB", "", []string{"SOURCE_DATAHUB"}},
		{"integration take over", OpUpdate, "synqcli", "SOURCE_DATAHUB", "synqcli", []string{"SOURCE_DATAHUB"}},
		{"integration delete", OpDelete, Namespace, "SOURCE_DATAHUB", "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := CheckOwnership(c.op, "owner", "id-1", c.namespace, c.source, c.expected)
			if c.wantErr == nil {
				if d.HasError() {
					t.Fatalf("unexpected error: %v", d)
				}
				return
			}
			if !d.HasError() || len(d) != 1 {
				t.Fatalf("want one error, got %v", d)
			}
			text := d[0].Summary() + " " + d[0].Detail()
			for _, w := range append(c.wantErr, `"id-1"`) {
				if !strings.Contains(text, w) {
					t.Errorf("%q does not contain %q", text, w)
				}
			}
		})
	}
}

func TestExpectedNamespace(t *testing.T) {
	for stored, want := range map[string]*string{"": nil, Namespace: nil, "synqcli": ptr("synqcli"), "app": ptr("app")} {
		got := ExpectedNamespace(stored)
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("ExpectedNamespace(%q) = %v, want %v", stored, got, want)
		}
	}
}

func ptr(s string) *string { return &s }

func TestNamespacePlanModifier(t *testing.T) {
	ctx := context.Background()
	m := NamespacePlanModifier()
	obj := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"config_namespace": tftypes.String}}
	plan := tfsdk.Plan{Raw: tftypes.NewValue(obj, map[string]tftypes.Value{"config_namespace": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})}

	for _, state := range []types.String{types.StringNull(), types.StringValue(""), types.StringValue(Namespace)} {
		resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
		m.PlanModifyString(ctx, planmodifier.StringRequest{Plan: plan, StateValue: state, PlanValue: types.StringUnknown()}, resp)
		if !resp.PlanValue.Equal(types.StringValue(Namespace)) {
			t.Errorf("state %v: plan = %v", state, resp.PlanValue)
		}
	}

	destroy := tfsdk.Plan{Raw: tftypes.NewValue(obj, nil)}
	resp := &planmodifier.StringResponse{PlanValue: types.StringNull()}
	m.PlanModifyString(ctx, planmodifier.StringRequest{Plan: destroy, PlanValue: types.StringNull()}, resp)
	if !resp.PlanValue.IsNull() {
		t.Errorf("destroy plan = %v", resp.PlanValue)
	}
}

func TestReadNamespace(t *testing.T) {
	cases := []struct {
		name   string
		prior  types.String
		stored string
		want   types.String
	}{
		{"stored namespace wins", types.StringValue(Namespace), "app", types.StringValue("app")},
		{"import of an unadopted object", types.StringNull(), "", types.StringNull()},
		{"server without namespaces", types.StringValue(Namespace), "", types.StringValue(Namespace)},
		{"unknown prior", types.StringUnknown(), "", types.StringNull()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ReadNamespace(c.prior, c.stored); !got.Equal(c.want) {
				t.Fatalf("ReadNamespace = %v, want %v", got, c.want)
			}
		})
	}
}
