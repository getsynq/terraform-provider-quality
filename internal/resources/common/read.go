package common

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/grpc/codes"
)

// NotFound handles the result of the read in Read. found is false if the
// batch get returned no object for the id.
//
// If err has the code NOT_FOUND, or err is nil and found is false, NotFound
// removes the resource from the state. Then the next plan creates it again.
// If err is another error, NotFound adds its diagnostics.
// NotFound returns true if Read must stop.
func NotFound(ctx context.Context, resp *resource.ReadResponse, action string, err error, found bool, mapper PathMapper) bool {
	if IsCode(err, codes.NotFound) || (err == nil && !found) {
		resp.State.RemoveResource(ctx)
		return true
	}
	if err != nil {
		resp.Diagnostics.Append(Diagnose(action, err, mapper)...)
		return true
	}
	return false
}

// IgnoreNotFound returns nil for a NOT_FOUND error. A delete of an object that
// is already gone succeeds.
func IgnoreNotFound(err error) error {
	if IsCode(err, codes.NotFound) {
		return nil
	}
	return err
}

// Etag gives the etag of the last read for an update or a delete request. It
// returns nil if the state has no etag. Send it on every write, and never
// retry a write that sent it: an ABORTED error must reach the user.
func Etag(v types.String) *string {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil
	}
	s := v.ValueString()
	return &s
}
