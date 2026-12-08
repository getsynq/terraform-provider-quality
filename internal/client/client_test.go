package client

import (
	"context"
	"net"
	"testing"

	"golang.org/x/oauth2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	grpcoauth "google.golang.org/grpc/credentials/oauth"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
)

// TestInsecureTokenSourceSendsToken calls a local server over a plain
// connection, as a test against a local API does. The call must carry the
// token.
func TestInsecureTokenSourceSendsToken(t *testing.T) {
	t.Skip("reproducer: the call has no token, fixed in the next commit")
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	srv := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		got = md.Get("authorization")
		return h(ctx, req)
	}))
	healthpb.RegisterHealthServer(srv, health.NewServer())
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	tokens := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "local-token", TokenType: "Bearer"})
	conn, err := grpc.NewClient(lis.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithPerRPCCredentials(insecureTokenSource{grpcoauth.TokenSource{TokenSource: tokens}}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := healthpb.NewHealthClient(conn).Check(context.Background(), &healthpb.HealthCheckRequest{}); err != nil {
		t.Fatalf("call over a plain connection: %v", err)
	}
	if len(got) != 1 || got[0] != "Bearer local-token" {
		t.Fatalf("authorization = %v, want [Bearer local-token]", got)
	}
}
