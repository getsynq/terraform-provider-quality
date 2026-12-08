// Package goldentest runs the golden output of the generator. The golden
// package is in testdata, so `go test ./...` does not find tests there.
package goldentest

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/getsynq/terraform-provider-quality/cmd/protoc-gen-quality-tfschema/testdata/golden/widget"
	"github.com/getsynq/terraform-provider-quality/cmd/protoc-gen-quality-tfschema/testdata/testpb"
)

func TestSchemaIsValid(t *testing.T) {
	if diags := widget.Schema().ValidateImplementation(context.Background()); diags.HasError() {
		t.Fatalf("%v", diags)
	}
}

func fullKitchen() *testpb.Kitchen {
	extra, _ := structpb.NewStruct(map[string]any{"a": 1.0, "b": []any{"x"}})
	part := testpb.Part_builder{Name: "door", Notes: []string{"red"}}.Build()
	return testpb.Kitchen_builder{
		Text:          "text",
		MaybeText:     proto.String(""),
		Flag:          true,
		Small:         -3,
		Big:           1 << 40,
		SmallUnsigned: 7,
		BigUnsigned:   1 << 50,
		SignedSmall:   -9,
		Fixed:         11,
		Ratio:         0.5,
		Precise:       0.25,
		Blob:          []byte{0, 1, 2},
		Color:         testpb.Color_COLOR_BLUE,
		Colors:        []testpb.Color{testpb.Color_COLOR_RED, testpb.Color_COLOR_BLUE},
		Numbers:       []int32{1, 2},
		LabelsMap:     map[string]string{"k": "v"},
		PartsByName:   map[string]*testpb.Part{"door": part},
		Parts:         []*testpb.Part{part},
		StartsAt:      timestamppb.New(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
		Timeout:       durationpb.New(90 * time.Second),
		Extra:         extra,
		AnyValue:      structpb.NewStringValue("x"),
		Times:         []*timestamppb.Timestamp{timestamppb.New(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))},
		Target:        testpb.Target_builder{None: &testpb.Target_Empty{}}.Build(),
		Label:         "label",
		Left:          "left",
		ByNumber:      proto.Int64(5),
		Cycle:         testpb.Cycle_builder{Value: "c"}.Build(),
		Commented:     "c",
	}.Build()
}

// TestKitchenRoundTrip converts a message to an object value and back.
func TestKitchenRoundTrip(t *testing.T) {
	ctx := context.Background()
	for name, msg := range map[string]*testpb.Kitchen{
		"full":  fullKitchen(),
		"empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			obj, diags := widget.KitchenObjectFromProto(ctx, msg)
			if diags.HasError() {
				t.Fatalf("%v", diags)
			}
			got, diags := widget.KitchenObjectToProto(ctx, path.Root("kitchen"), obj)
			if diags.HasError() {
				t.Fatalf("%v", diags)
			}
			if !proto.Equal(msg, got) {
				t.Errorf("round trip:\nwant %v\ngot  %v", msg, got)
			}
		})
	}
}

func TestZeroValues(t *testing.T) {
	ctx := context.Background()
	var m widget.KitchenModel
	if diags := m.FromProto(ctx, &testpb.Kitchen{}); diags.HasError() {
		t.Fatalf("%v", diags)
	}
	// A field without presence reads as its zero value, which is also the
	// default of the attribute.
	if m.Text.IsNull() || m.Text.ValueString() != "" {
		t.Errorf("text = %v, want \"\"", m.Text)
	}
	if m.Parts.IsNull() || len(m.Parts.Elements()) != 0 {
		t.Errorf("parts = %v, want an empty list", m.Parts)
	}
	if m.Color.ValueString() != "COLOR_UNSPECIFIED" {
		t.Errorf("color = %v, want COLOR_UNSPECIFIED", m.Color)
	}
	// A field with presence and a member of a message-level oneof read as null.
	for name, v := range map[string]interface{ IsNull() bool }{
		"maybe_text": m.MaybeText,
		"starts_at":  m.StartsAt,
		"target":     m.Target,
		"left":       m.Left,
		"by_name":    m.ByName,
	} {
		if !v.IsNull() {
			t.Errorf("%s = %v, want null", name, v)
		}
	}
}

func TestConversionErrors(t *testing.T) {
	ctx := context.Background()
	obj, diags := widget.KitchenObjectFromProto(ctx, fullKitchen())
	if diags.HasError() {
		t.Fatalf("%v", diags)
	}
	attrs := obj.Attributes()
	attrs["small"] = types.Int64Value(1 << 40)
	attrs["color"] = types.StringValue("COLOR_GREEN")
	bad, d := types.ObjectValue(obj.AttributeTypes(ctx), attrs)
	if d.HasError() {
		t.Fatalf("%v", d)
	}
	_, diags = widget.KitchenObjectToProto(ctx, path.Root("kitchen"), bad)
	if diags.ErrorsCount() != 2 {
		t.Fatalf("errors = %v, want 2", diags)
	}
	for _, want := range []path.Path{path.Root("kitchen").AtName("small"), path.Root("kitchen").AtName("color")} {
		found := false
		for _, e := range diags.Errors() {
			if p, ok := e.(interface{ Path() path.Path }); ok && p.Path().Equal(want) {
				found = true
			}
		}
		if !found {
			t.Errorf("no error at %s: %v", want, diags)
		}
	}
}

// TestRoot reads the read message and writes the upsert message.
func TestRoot(t *testing.T) {
	ctx := context.Background()
	read := testpb.Widget_builder{
		Id:            "6a1f0d2e-3c55-4d1c-9b2e-0f8f5b1c2d3e",
		EntityId:      "widget-1",
		Name:          "w",
		Tags:          []string{"a", "b"},
		Kitchen:       fullKitchen(),
		RenderedQuery: "canonical",
		Etag:          "e1",
		ParentId:      "parent",
	}.Build()
	var m widget.Model
	if diags := m.FromProto(ctx, read); diags.HasError() {
		t.Fatalf("%v", diags)
	}
	if m.Query.ValueString() != "canonical" {
		t.Errorf("query = %v, want the rendered query", m.Query)
	}
	got, diags := m.ToProto(ctx)
	if diags.HasError() {
		t.Fatalf("%v", diags)
	}
	want := testpb.WidgetRequest_builder{
		Id:       read.GetId(),
		Name:     proto.String("w"),
		Tags:     testpb.TagList_builder{Tags: []string{"a", "b"}}.Build(),
		Kitchen:  fullKitchen(),
		Query:    "canonical",
		Etag:     proto.String("e1"),
		ParentId: "parent",
	}.Build()
	if !proto.Equal(want, got) {
		t.Errorf("upsert:\nwant %v\ngot  %v", want, got)
	}
}

// TestWriteOnlyRead checks that a read does not put a masked secret into an
// attribute: each `<field>_wo` and `<field>_wo_version` reads as null.
func TestWriteOnlyRead(t *testing.T) {
	ctx := context.Background()
	msg := fullKitchen()
	msg.SetApiKey("")
	msg.SetSettings(testpb.Settings_builder{Host: proto.String("h"), Password: proto.String("")}.Build())
	var m widget.KitchenModel
	if diags := m.FromProto(ctx, msg); diags.HasError() {
		t.Fatalf("%v", diags)
	}
	if !m.ApiKeyWo.IsNull() || !m.ApiKeyWoVersion.IsNull() {
		t.Errorf("api_key_wo = %v, api_key_wo_version = %v, want null", m.ApiKeyWo, m.ApiKeyWoVersion)
	}
	var s widget.SettingsModel
	if diags := m.Settings.As(ctx, &s, basetypes.ObjectAsOptions{}); diags.HasError() {
		t.Fatalf("%v", diags)
	}
	if !s.PasswordWo.IsNull() || !s.PasswordWoVersion.IsNull() {
		t.Errorf("password_wo = %v, password_wo_version = %v, want null", s.PasswordWo, s.PasswordWoVersion)
	}
	if s.Host.ValueString() != "h" {
		t.Errorf("host = %v, want h", s.Host)
	}
}

// TestWriteOnlyWrite checks that a set `<field>_wo` goes to its field, and
// that WriteOnly() names each secret field of the upsert message.
func TestWriteOnlyWrite(t *testing.T) {
	ctx := context.Background()
	m := widget.SettingsModel{
		Host:              types.StringValue("h"),
		Names:             types.ListNull(types.StringType),
		Main:              types.ObjectNull(widget.ServerModel{}.AttrTypes()),
		Extra:             types.ListNull(types.ObjectType{AttrTypes: widget.PartModel{}.AttrTypes()}),
		PasswordWo:        types.StringValue("secret"),
		PasswordWoVersion: types.Int64Value(1),
		Certificate:       types.ObjectNull(widget.CertificateModel{}.AttrTypes()),
	}
	got, diags := m.ToProto(ctx, path.Root("kitchen").AtName("settings"))
	if diags.HasError() {
		t.Fatalf("%v", diags)
	}
	if want := (testpb.Settings_builder{Host: proto.String("h"), Password: proto.String("secret")}.Build()); !proto.Equal(want, got) {
		t.Errorf("settings:\nwant %v\ngot  %v", want, got)
	}

	req := &testpb.WidgetRequest{}
	for i, w := range widget.WriteOnly() {
		if err := w.SetString(req, fmt.Sprintf("s%d", i)); err != nil {
			t.Fatalf("%s: %v", w.Value, err)
		}
	}
	k := req.GetKitchen()
	// The certificate arm replaces the password arm of the same oneof.
	if k.GetApiKey() != "s0" || k.GetSettings().GetCertificate().GetPrivateKey() != "s2" {
		t.Errorf("request = %v, want api_key s0 and certificate.private_key s2", req)
	}
}
