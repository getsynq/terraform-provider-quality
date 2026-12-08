package client

import (
	"context"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// UpgradeHint is the text of an UNIMPLEMENTED error. The API removes a
// deprecated method only after a provider release that no longer calls it,
// so an UNIMPLEMENTED answer means that this provider version is too old.
const UpgradeHint = "The Coalesce Quality API does not support %s any more. " +
	"Upgrade the provider to the latest version: change the version constraint in required_providers " +
	"and run `tofu init -upgrade` or `terraform init -upgrade`."

// unimplementedInterceptor replaces the bare UNIMPLEMENTED error of gRPC with
// an error that tells the user to upgrade the provider. The code stays
// UNIMPLEMENTED, so a caller can still test it with status.Code.
func unimplementedInterceptor(
	ctx context.Context, method string, req, reply any,
	cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption,
) error {
	err := invoker(ctx, method, req, reply, cc, opts...)
	if status.Code(err) == codes.Unimplemented {
		return status.Error(codes.Unimplemented, fmt.Sprintf(UpgradeHint, method)+
			" Server message: "+status.Convert(err).Message())
	}
	return err
}
