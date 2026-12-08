package common

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func readResponse() *resource.ReadResponse {
	s := schema.Schema{Attributes: map[string]schema.Attribute{"id": schema.StringAttribute{Computed: true}}}
	obj := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"id": tftypes.String}}
	return &resource.ReadResponse{State: tfsdk.State{
		Schema: s,
		Raw:    tftypes.NewValue(obj, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, "id-1")}),
	}}
}

func TestNotFound(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name        string
		err         error
		found       bool
		wantStop    bool
		wantRemoved bool
		wantErr     bool
	}{
		{"found", nil, true, false, false, false},
		{"empty batch get", nil, false, true, true, false},
		{"not found code", status.Error(codes.NotFound, "gone"), false, true, true, false},
		{"other error", status.Error(codes.Internal, "boom"), false, true, false, true},
		{"plain error", errors.New("boom"), true, true, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := readResponse()
			stop := NotFound(ctx, resp, "read the owner", c.err, c.found, nil)
			if stop != c.wantStop {
				t.Errorf("stop = %v", stop)
			}
			if resp.State.Raw.IsNull() != c.wantRemoved {
				t.Errorf("removed = %v", resp.State.Raw.IsNull())
			}
			if resp.Diagnostics.HasError() != c.wantErr {
				t.Errorf("diagnostics = %v", resp.Diagnostics)
			}
		})
	}
}

func TestIgnoreNotFound(t *testing.T) {
	if IgnoreNotFound(status.Error(codes.NotFound, "gone")) != nil {
		t.Error("NOT_FOUND must become nil")
	}
	other := status.Error(codes.Aborted, "etag")
	if IgnoreNotFound(other) != other {
		t.Error("other errors must pass")
	}
}

func TestEtag(t *testing.T) {
	if Etag(types.StringNull()) != nil || Etag(types.StringUnknown()) != nil || Etag(types.StringValue("")) != nil {
		t.Error("no etag must give nil")
	}
	if e := Etag(types.StringValue("abc")); e == nil || *e != "abc" {
		t.Errorf("got %v", e)
	}
}
