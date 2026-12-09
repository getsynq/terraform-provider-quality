package client

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestUnimplementedInterceptor(t *testing.T) {
	invoker := func(context.Context, string, any, any, *grpc.ClientConn, ...grpc.CallOption) error {
		return status.Error(codes.Unimplemented, "unknown method Upsert")
	}
	err := unimplementedInterceptor(context.Background(), "/example.v1.ExampleService/Upsert", nil, nil, nil, invoker)
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("code = %v, want Unimplemented", status.Code(err))
	}
	msg := status.Convert(err).Message()
	for _, want := range []string{"Upgrade the provider", "ExampleService/Upsert", "unknown method Upsert"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q does not contain %q", msg, want)
		}
	}
	// The message names the service and the method, not the proto package.
	if strings.Contains(msg, "example.v1") {
		t.Errorf("message %q contains the proto package", msg)
	}
}

func TestOtherErrorsPassThrough(t *testing.T) {
	want := status.Error(codes.Aborted, "etag mismatch")
	invoker := func(context.Context, string, any, any, *grpc.ClientConn, ...grpc.CallOption) error { return want }
	if got := unimplementedInterceptor(context.Background(), "/x/Y", nil, nil, nil, invoker); got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}
