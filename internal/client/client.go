// Package client opens the gRPC connection to the Coalesce Quality public API.
package client

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"

	qualityoauth "github.com/getsynq/quality-oauth-go"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	grpcoauth "google.golang.org/grpc/credentials/oauth"
)

// Config holds the connection settings after the provider merged its block
// with the environment.
type Config struct {
	// Region is a region name, for example "eu". Endpoint overrides it.
	Region string
	// Endpoint is a gRPC target, host:port.
	Endpoint string
	// ClientID and ClientSecret are the OAuth2 client credentials.
	ClientID     string
	ClientSecret string
	// UserAgent is sent on every call.
	UserAgent string
}

// Client is the connection that every resource and data source uses.
type Client struct {
	Conn   *grpc.ClientConn
	Target qualityoauth.Target
}

// New resolves the target, gets a token source for the client credentials
// and opens the connection. It makes no call: the first RPC gets the token.
func New(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, errors.New("no client credentials: set client_id and client_secret, or " +
			qualityoauth.ClientIDEnvVar + " and " + qualityoauth.ClientSecretEnvVar)
	}
	target, err := resolveTarget(cfg.Region, cfg.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("resolve the API endpoint: %w", err)
	}

	cc := clientcredentials.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		TokenURL:     qualityoauth.OAuthTokenURL(target),
		AuthStyle:    oauth2.AuthStyleInParams,
	}
	// The token source outlives ctx, so it gets its own background context.
	tokens := oauth2.ReuseTokenSource(nil, cc.TokenSource(context.Background()))

	opts := []grpc.DialOption{
		grpc.WithUserAgent(cfg.UserAgent),
		// Without the authority the API returns UNIMPLEMENTED for every call.
		grpc.WithAuthority(target.Host),
		grpc.WithChainUnaryInterceptor(unimplementedInterceptor),
	}
	if isLocal(target.Host) {
		opts = append(opts,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpc.WithPerRPCCredentials(insecureTokenSource{grpcoauth.TokenSource{TokenSource: tokens}}),
		)
	} else {
		opts = append(opts,
			grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12})),
			grpc.WithPerRPCCredentials(grpcoauth.TokenSource{TokenSource: tokens}),
		)
	}

	conn, err := grpc.NewClient(target.Endpoint, opts...)
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", target.Endpoint, err)
	}
	return &Client{Conn: conn, Target: target}, nil
}

// Dialer opens the network connection for a call of NewWithDialer, for
// example the Dial method of a bufconn listener.
type Dialer func(ctx context.Context, addr string) (net.Conn, error)

// NewWithDialer opens a connection with no TLS and no credentials through
// dialer. Only tests use it, with the in-process fake API of internal/fakeapi.
// The connection has the same interceptors as the connection of New.
func NewWithDialer(dialer Dialer, userAgent string) (*Client, error) {
	conn, err := grpc.NewClient("passthrough:///fakeapi",
		grpc.WithUserAgent(userAgent),
		grpc.WithContextDialer(dialer),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(unimplementedInterceptor),
	)
	if err != nil {
		return nil, fmt.Errorf("connect through the dialer: %w", err)
	}
	return &Client{Conn: conn}, nil
}

// Close closes the connection.
func (c *Client) Close() error { return c.Conn.Close() }

// resolveTarget never reads the credential store of the browser login: a plan on a
// laptop must not go to the region of the last browser login.
// The provider passes the block values, or the environment values if the
// block does not set them. An endpoint wins over a region.
func resolveTarget(region, endpoint string) (qualityoauth.Target, error) {
	if endpoint != "" {
		t := qualityoauth.TargetForEndpoint(endpoint)
		return t, t.Validate()
	}
	if region == "" {
		region = qualityoauth.DefaultRegion
	}
	return qualityoauth.TargetForRegion(region)
}

func isLocal(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || strings.HasSuffix(host, ".localhost")
}

// insecureTokenSource sends the token over a plain connection. Only a local
// endpoint uses it, for tests against a local server. grpcoauth.TokenSource
// cannot do this: its GetRequestMetadata refuses a connection with no TLS.
type insecureTokenSource struct{ grpcoauth.TokenSource }

func (ts insecureTokenSource) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	token, err := ts.Token()
	if err != nil {
		return nil, err
	}
	return map[string]string{"authorization": token.Type() + " " + token.AccessToken}, nil
}

func (insecureTokenSource) RequireTransportSecurity() bool { return false }
