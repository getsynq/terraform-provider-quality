package client

import "buf.build/gen/go/getsynq/api/grpc/go/synq/owners/v1/ownersv1grpc"

// validateOnly lists the RPCs that get validate_only = true in the plan check.
//
// A server that does not know validate_only ignores the field and writes the
// object. So an RPC goes into this list with true only in the provider release
// after the server change runs in every region. An RPC that is not in the list
// is disabled.
var validateOnly = map[string]bool{
	ownersv1grpc.OwnersService_UpsertOwner_FullMethodName:     false,
	ownersv1grpc.OwnersService_UpsertOwnership_FullMethodName: false,
}

// ValidateOnlyEnabled tells if the plan check can send the RPC with
// validate_only. rpc is the full gRPC method name, for example
// "/synq.owners.v1.OwnersService/UpsertOwner".
func ValidateOnlyEnabled(rpc string) bool {
	return validateOnly[rpc]
}
