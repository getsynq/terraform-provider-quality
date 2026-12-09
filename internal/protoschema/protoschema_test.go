package protoschema

import (
	"slices"
	"strings"
	"testing"

	platformsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/platforms/v1"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/getsynq/terraform-provider-quality/cmd/protoc-gen-quality-tfschema/testdata/testpb"
)

func TestRequired(t *testing.T) {
	kitchen := (&testpb.Kitchen{}).ProtoReflect().Descriptor()
	request := (&testpb.WidgetRequest{}).ProtoReflect().Descriptor()
	part := (&testpb.Part{}).ProtoReflect().Descriptor()
	tests := []struct {
		md    protoreflect.MessageDescriptor
		field string
		want  bool
	}{
		{kitchen, "text", false},
		{kitchen, "small", true},          // gt: 0
		{kitchen, "colors", true},         // min_items: 1
		{kitchen, "pattern_empty", false}, // the pattern accepts ""
		{kitchen, "ignored", false},       // IGNORE_IF_ZERO_VALUE
		{kitchen, "left", false},          // in a message-level oneof
		{request, "id", true},             // uuid
		{request, "name", false},          // proto3 optional: min_len applies only when set
		{request, "kitchen", true},        // required: true
		{request, "parent_id", true},      // the pattern rejects ""
		{part, "name", true},              // min_len: 1
		{part, "notes", false},
	}
	for _, tt := range tests {
		fd := tt.md.Fields().ByName(protoreflect.Name(tt.field))
		if fd == nil {
			t.Fatalf("%s has no field %s", tt.md.FullName(), tt.field)
		}
		if got := Required(fd); got != tt.want {
			t.Errorf("Required(%s.%s) = %v, want %v", tt.md.Name(), tt.field, got, tt.want)
		}
	}
}

func TestOneofs(t *testing.T) {
	target := (&testpb.Target{}).ProtoReflect().Descriptor()
	if !OneofRequired(target.Oneofs().ByName("kind")) {
		t.Error("Target.kind is not required")
	}
	kitchen := (&testpb.Kitchen{}).ProtoReflect().Descriptor()
	if OneofRequired(kitchen.Oneofs().ByName("choice")) {
		t.Error("Kitchen.choice is required")
	}
	mos := MessageOneofs(kitchen)
	if len(mos) != 1 || !mos[0].Required || len(mos[0].Fields) != 2 {
		t.Fatalf("MessageOneofs = %+v, want one required rule with two fields", mos)
	}
}

func TestComment(t *testing.T) {
	tests := []struct {
		leading, trailing, want string
	}{
		{" One line.\n", "", "One line."},
		{" A paragraph\n on two lines.\n", " Trailing.\n", "A paragraph on two lines.\n\nTrailing."},
		{" buf:lint:ignore ENUM_ZERO_VALUE_SUFFIX\n Text.\n", "", "Text."},
		{" Intro:\n - one\n - two\n   continued\n\n End.\n", "", "Intro:\n- one\n- two continued\n\nEnd."},
	}
	for _, tt := range tests {
		if got := Comment(tt.leading, tt.trailing); got != tt.want {
			t.Errorf("Comment(%q, %q) = %q, want %q", tt.leading, tt.trailing, got, tt.want)
		}
	}
}

func TestEnumValues(t *testing.T) {
	got := EnumValues(testpb.Color(0).Descriptor())
	if len(got) != 2 || got[0] != "COLOR_RED" || got[1] != "COLOR_BLUE" {
		t.Errorf("EnumValues = %v", got)
	}
}

// The docs do not show the old product name. A value with it is still valid,
// as an enum attribute has no OneOf validator.
func TestEnumValuesLeavesOutTheOldProductName(t *testing.T) {
	got := EnumValues(platformsv1.DataPlatformType(0).Descriptor())
	if !slices.Contains(got, "DATA_PLATFORM_TYPE_SNOWFLAKE") {
		t.Fatalf("EnumValues = %v, want the warehouse values", got)
	}
	for _, v := range got {
		if strings.Contains(v, "SYNQ") {
			t.Errorf("EnumValues has %s", v)
		}
	}
}
