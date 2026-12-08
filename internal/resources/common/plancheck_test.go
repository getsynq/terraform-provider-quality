package common

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func lookup(exists bool, ns string, err error) Reference {
	return Reference{Kind: "owner", Lookup: func(context.Context) (bool, string, error) { return exists, ns, err }}
}

func TestCheckPlan(t *testing.T) {
	ctx := context.Background()
	on := func(string) bool { return true }
	off := func(string) bool { return false }

	cases := []struct {
		name     string
		check    PlanCheck
		sendErr  error
		wantSent bool
		wantSev  []diag.Severity
		wantText string
	}{
		{name: "ok", check: PlanCheck{HasValidateOnly: true, Enabled: on}, wantSent: true},
		{name: "rpc disabled", check: PlanCheck{HasValidateOnly: true, Enabled: off}},
		{name: "default switch is off", check: PlanCheck{RPC: "/synq.owners.v1.OwnersService/UpsertOwner", HasValidateOnly: true}},
		{name: "no validate_only field", check: PlanCheck{Enabled: on}},
		{name: "configured unknown", check: PlanCheck{HasValidateOnly: true, Enabled: on, ConfiguredUnknown: true}},
		{name: "reference missing", check: PlanCheck{HasValidateOnly: true, Enabled: on, References: []Reference{lookup(false, "", nil)}}},
		{name: "reference not found code", check: PlanCheck{HasValidateOnly: true, Enabled: on, References: []Reference{lookup(false, "", status.Error(codes.NotFound, ""))}}},
		{name: "reference not adopted", check: PlanCheck{HasValidateOnly: true, Enabled: on, References: []Reference{lookup(true, "", nil)}}},
		{name: "reference lookup fails", check: PlanCheck{HasValidateOnly: true, Enabled: on, References: []Reference{lookup(true, "", status.Error(codes.Unavailable, "down"))}},
			wantSev: []diag.Severity{diag.SeverityWarning}},
		{name: "reference managed", check: PlanCheck{HasValidateOnly: true, Enabled: on, References: []Reference{lookup(true, Namespace, nil)}}, wantSent: true},
		{name: "invalid argument", check: PlanCheck{HasValidateOnly: true, Enabled: on}, sendErr: status.Error(codes.InvalidArgument, "title is empty"),
			wantSent: true, wantSev: []diag.Severity{diag.SeverityError}, wantText: "title is empty"},
		{name: "failed precondition", check: PlanCheck{HasValidateOnly: true, Enabled: on}, sendErr: status.Error(codes.FailedPrecondition, "owner missing"),
			wantSent: true, wantSev: []diag.Severity{diag.SeverityError}, wantText: "FAILED_PRECONDITION"},
		{name: "aborted", check: PlanCheck{HasValidateOnly: true, Enabled: on}, sendErr: status.Error(codes.Aborted, "etag"),
			wantSent: true, wantSev: []diag.Severity{diag.SeverityError}, wantText: "refresh"},
		{name: "unavailable", check: PlanCheck{HasValidateOnly: true, Enabled: on}, sendErr: status.Error(codes.Unavailable, "down"),
			wantSent: true, wantSev: []diag.Severity{diag.SeverityWarning}, wantText: "plan continues"},
		{name: "deadline", check: PlanCheck{HasValidateOnly: true, Enabled: on}, sendErr: status.Error(codes.DeadlineExceeded, "slow"),
			wantSent: true, wantSev: []diag.Severity{diag.SeverityWarning}},
		{name: "unimplemented", check: PlanCheck{HasValidateOnly: true, Enabled: on}, sendErr: status.Error(codes.Unimplemented, "upgrade"),
			wantSent: true, wantSev: []diag.Severity{diag.SeverityWarning}},
		{name: "plain error", check: PlanCheck{HasValidateOnly: true, Enabled: on}, sendErr: errors.New("boom"),
			wantSent: true, wantSev: []diag.Severity{diag.SeverityError}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sent := false
			c.check.Action = "create the owner"
			c.check.Send = func(context.Context) error { sent = true; return c.sendErr }
			d := CheckPlan(ctx, c.check)
			if sent != c.wantSent {
				t.Errorf("sent = %v", sent)
			}
			if len(d) != len(c.wantSev) {
				t.Fatalf("got %v", d)
			}
			for i, s := range c.wantSev {
				if d[i].Severity() != s {
					t.Errorf("severity %d = %v", i, d[i].Severity())
				}
			}
			if c.wantText != "" && !strings.Contains(d[0].Detail(), c.wantText) {
				t.Errorf("detail %q does not contain %q", d[0].Detail(), c.wantText)
			}
		})
	}
}

var testObj = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
	"id":    tftypes.String,
	"title": tftypes.String,
	"nested": tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"name":     tftypes.String,
		"computed": tftypes.String,
	}},
}}

func val(id, title any, nested any) tftypes.Value {
	nestedType := testObj.AttributeTypes["nested"]
	return tftypes.NewValue(testObj, map[string]tftypes.Value{
		"id":     tftypes.NewValue(tftypes.String, id),
		"title":  tftypes.NewValue(tftypes.String, title),
		"nested": tftypes.NewValue(nestedType, nested),
	})
}

func nested(name, computed any) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name":     tftypes.NewValue(tftypes.String, name),
		"computed": tftypes.NewValue(tftypes.String, computed),
	}
}

func TestConfiguredUnknown(t *testing.T) {
	u := tftypes.UnknownValue
	cases := []struct {
		name   string
		config tftypes.Value
		plan   tftypes.Value
		want   bool
	}{
		{"all known", val(nil, "a", nested("n", nil)), val("id", "a", nested("n", "c")), false},
		{"computed id unknown", val(nil, "a", nil), val(u, "a", nil), false},
		{"nested computed unknown", val(nil, "a", nested("n", nil)), val(u, "a", nested("n", u)), false},
		{"configured attribute unknown", val(nil, u, nil), val(u, u, nil), true},
		{"configured nested attribute unknown", val(nil, "a", nested(u, nil)), val("id", "a", nested(u, "c")), true},
		{"whole configured object unknown", val(nil, "a", u), val("id", "a", u), true},
		{"plan modifier made a configured value unknown", val(nil, "a", nil), val("id", u, nil), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ConfiguredUnknown(c.config, c.plan)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func modifyPlan(state, plan tftypes.Value) (resource.ModifyPlanRequest, *resource.ModifyPlanResponse) {
	s := schema.Schema{Attributes: map[string]schema.Attribute{
		"id":    schema.StringAttribute{Computed: true},
		"title": schema.StringAttribute{Required: true},
		"nested": schema.SingleNestedAttribute{Optional: true, Attributes: map[string]schema.Attribute{
			"name":     schema.StringAttribute{Optional: true},
			"computed": schema.StringAttribute{Computed: true},
		}},
	}}
	req := resource.ModifyPlanRequest{
		State: tfsdk.State{Schema: s, Raw: state},
		Plan:  tfsdk.Plan{Schema: s, Raw: plan},
	}
	return req, &resource.ModifyPlanResponse{Plan: req.Plan}
}

func TestSetIDOnCreate(t *testing.T) {
	ctx := context.Background()
	null := tftypes.NewValue(testObj, nil)

	req, resp := modifyPlan(null, val(tftypes.UnknownValue, "a", nil))
	id, d := SetIDOnCreate(ctx, req, resp)
	if d.HasError() {
		t.Fatal(d)
	}
	if _, err := uuid.Parse(id); err != nil {
		t.Fatalf("id %q is not a UUID", id)
	}
	var got types.String
	resp.Plan.GetAttribute(ctx, path.Root("id"), &got)
	if got.ValueString() != id {
		t.Errorf("plan id = %v, want %v", got, id)
	}

	req, resp = modifyPlan(val("old", "a", nil), val("old", "b", nil))
	if id, _ := SetIDOnCreate(ctx, req, resp); id != "old" {
		t.Errorf("update id = %q", id)
	}

	req, resp = modifyPlan(val("old", "a", nil), null)
	if id, d := SetIDOnCreate(ctx, req, resp); id != "" || d.HasError() || !resp.Plan.Raw.IsNull() {
		t.Errorf("destroy: id %q, %v", id, d)
	}
}
