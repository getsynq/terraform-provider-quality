package entity

import (
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// TestArmsMatchProto checks that each arm is a message field of the oneof
// Identifier.id, and that each arm lists every field of its message with a
// description.
func TestArmsMatchProto(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range arms {
		if seen[a.name] {
			t.Errorf("arm %s is twice in the list", a.name)
		}
		seen[a.name] = true
		fd := armDescriptor(a.name)
		if fd == nil || fd.ContainingOneof() == nil || fd.ContainingOneof().Name() != "id" || fd.Kind() != protoreflect.MessageKind {
			t.Errorf("arm %s is not a message arm of the oneof Identifier.id", a.name)
			continue
		}
		fields := fd.Message().Fields()
		if fields.Len() != len(a.fields) {
			t.Errorf("arm %s lists %d fields, the proto message has %d", a.name, len(a.fields), fields.Len())
		}
		for i := range fields.Len() {
			f := fields.Get(i)
			if f.Kind() != protoreflect.StringKind || f.IsList() {
				t.Errorf("field %s.%s is not a string", a.name, f.Name())
			}
			if a.fields[string(f.Name())] == "" {
				t.Errorf("field %s.%s has no description", a.name, f.Name())
			}
		}
	}
	if armDescriptor("synq_path") == nil {
		t.Error("Identifier has no synq_path arm")
	}
}
