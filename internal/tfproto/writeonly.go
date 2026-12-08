package tfproto

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// WriteOnly is one secret field of a resource. The generated WriteOnly()
// function of a resource lists them.
type WriteOnly struct {
	// Value is the path of the write-only `<field>_wo` attribute.
	Value path.Path
	// Version is the path of the `<field>_wo_version` attribute.
	Version path.Path
	// Fields are the proto field names from the upsert message to the secret.
	Fields []protoreflect.Name
}

// SetString sets the secret field of msg to value. It makes each message on
// the way, and it sets the arm of each oneof on the way.
func (w WriteOnly) SetString(msg proto.Message, value string) error {
	m := msg.ProtoReflect()
	for i, name := range w.Fields {
		fd := m.Descriptor().Fields().ByName(name)
		if fd == nil {
			return fmt.Errorf("%s has no field %s", m.Descriptor().FullName(), name)
		}
		if fd.IsList() || fd.IsMap() {
			return fmt.Errorf("%s.%s is a list or a map", m.Descriptor().FullName(), name)
		}
		if i == len(w.Fields)-1 {
			if fd.Kind() != protoreflect.StringKind {
				return fmt.Errorf("%s.%s is not a string", m.Descriptor().FullName(), name)
			}
			m.Set(fd, protoreflect.ValueOfString(value))
			return nil
		}
		if fd.Kind() != protoreflect.MessageKind {
			return fmt.Errorf("%s.%s is not a message", m.Descriptor().FullName(), name)
		}
		m = m.Mutable(fd).Message()
	}
	return fmt.Errorf("the write-only field has no path")
}
