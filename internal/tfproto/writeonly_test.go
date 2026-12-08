package tfproto

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/apipb"
)

func TestWriteOnlySetString(t *testing.T) {
	// apipb.Api has a string (name), a message (source_context) and a list
	// (methods).
	msg := &apipb.Api{}
	ok := WriteOnly{Fields: []protoreflect.Name{"source_context", "file_name"}}
	if err := ok.SetString(msg, "secret"); err != nil {
		t.Fatal(err)
	}
	if msg.GetSourceContext().GetFileName() != "secret" {
		t.Errorf("msg = %v", msg)
	}
	for fields, want := range map[string]string{
		"nothing":      "has no field",
		"methods.name": "is a list",
		"name.x":       "is not a message",
		"syntax":       "is not a string",
	} {
		w := WriteOnly{}
		for _, f := range strings.Split(fields, ".") {
			w.Fields = append(w.Fields, protoreflect.Name(f))
		}
		if err := w.SetString(&apipb.Api{}, "s"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error = %v, want %q", fields, err, want)
		}
	}
}
