package fakeapi_test

import (
	"context"
	"slices"
	"testing"

	integrationsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/integrations/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
)

func snowflakeConfig(conf *integrationsv1.SnowflakeCloudConf) *integrationsv1.IntegrationConfig {
	return integrationsv1.IntegrationConfig_builder{Snowflake: conf}.Build()
}

func TestIntegrationSecretsAndMerge(t *testing.T) {
	s, c := fakeapi.Start(t)
	ctx := context.Background()
	api := c.Integrations()

	created := must(api.CreateIntegration(ctx, integrationsv1.CreateIntegrationRequest_builder{
		Title: "warehouse",
		Config: snowflakeConfig(integrationsv1.SnowflakeCloudConf_builder{
			User:      proto.String("quality"),
			Password:  proto.String("p1"),
			Account:   proto.String("xy12345"),
			Databases: []string{"A", "B"},
		}.Build()),
	}.Build())).GetIntegration()
	if created.GetId() == "" || created.GetEtag() == "" {
		t.Fatalf("integration = %v", created)
	}
	// A read masks the secret, and the arm stays set.
	if sf := created.GetConfig().GetSnowflake(); !sf.HasPassword() || sf.GetPassword() != "" {
		t.Fatalf("password on read = %q, has = %v, want present and empty", sf.GetPassword(), sf.HasPassword())
	}

	// An update with no password, no user and an empty string for the account
	// keeps them. The list that it sets replaces the stored list.
	updated := must(api.UpdateIntegration(ctx, integrationsv1.UpdateIntegrationRequest_builder{
		IntegrationId: created.GetId(),
		Etag:          proto.String(created.GetEtag()),
		Config: snowflakeConfig(integrationsv1.SnowflakeCloudConf_builder{
			Account:   proto.String(""),
			Databases: []string{"C"},
		}.Build()),
	}.Build())).GetIntegration()
	stored := s.IntegrationConfig(created.GetId()).GetSnowflake()
	if stored.GetPassword() != "p1" || stored.GetUser() != "quality" || stored.GetAccount() != "xy12345" {
		t.Errorf("stored = %v, want the password, user and account kept", stored)
	}
	if !slices.Equal(stored.GetDatabases(), []string{"C"}) {
		t.Errorf("databases = %v, want [C]", stored.GetDatabases())
	}
	if updated.GetTitle() != "warehouse" {
		t.Errorf("title = %q, want it kept", updated.GetTitle())
	}

	// A stale etag is a conflict.
	_, err := api.UpdateIntegration(ctx, integrationsv1.UpdateIntegrationRequest_builder{
		IntegrationId: created.GetId(),
		Etag:          proto.String(created.GetEtag()),
		Config:        snowflakeConfig(&integrationsv1.SnowflakeCloudConf{}),
	}.Build())
	wantCode(t, err, codes.Aborted)

	// Another type fails.
	_, err = api.UpdateIntegration(ctx, integrationsv1.UpdateIntegrationRequest_builder{
		IntegrationId: created.GetId(),
		Config:        integrationsv1.IntegrationConfig_builder{Postgres: &integrationsv1.PostgresCloudConf{}}.Build(),
	}.Build())
	wantCode(t, err, codes.FailedPrecondition)

	// A key pair replaces the password arm.
	must(api.UpdateIntegration(ctx, integrationsv1.UpdateIntegrationRequest_builder{
		IntegrationId: created.GetId(),
		Config: snowflakeConfig(integrationsv1.SnowflakeCloudConf_builder{
			KeyPair: integrationsv1.SnowflakeKeyPairAuth_builder{PrivateKeySecret: proto.String("k1")}.Build(),
		}.Build()),
	}.Build()))
	if sf := s.IntegrationConfig(created.GetId()).GetSnowflake(); sf.HasPassword() || sf.GetKeyPair().GetPrivateKeySecret() != "k1" {
		t.Errorf("stored = %v, want the key pair only", sf)
	}

	// Disable, then disable again: the second call is a no-op.
	disabled := must(api.DisableIntegration(ctx, integrationsv1.DisableIntegrationRequest_builder{IntegrationId: created.GetId()}.Build())).GetIntegration()
	again := must(api.DisableIntegration(ctx, integrationsv1.DisableIntegrationRequest_builder{IntegrationId: created.GetId()}.Build())).GetIntegration()
	if !disabled.GetDisabled() || again.GetEtag() != disabled.GetEtag() {
		t.Errorf("disable: %v then %v", disabled, again)
	}

	must(api.DeleteIntegration(ctx, integrationsv1.DeleteIntegrationRequest_builder{IntegrationId: created.GetId()}.Build()))
	_, err = api.GetIntegration(ctx, integrationsv1.GetIntegrationRequest_builder{IntegrationId: created.GetId()}.Build())
	wantCode(t, err, codes.NotFound)
	_, err = api.DeleteIntegration(ctx, integrationsv1.DeleteIntegrationRequest_builder{IntegrationId: created.GetId()}.Build())
	wantCode(t, err, codes.NotFound)
}

func TestIntegrationOutputs(t *testing.T) {
	_, c := fakeapi.Start(t)
	ctx := context.Background()
	in := must(c.Integrations().CreateIntegration(ctx, integrationsv1.CreateIntegrationRequest_builder{
		Title: "managed key",
		Config: snowflakeConfig(integrationsv1.SnowflakeCloudConf_builder{
			KeyPair: &integrationsv1.SnowflakeKeyPairAuth{},
		}.Build()),
	}.Build())).GetIntegration()
	if in.GetOutputs().GetSnowflake().GetPublicKey() != fakeapi.FakePublicKey {
		t.Errorf("outputs = %v, want the generated public key", in.GetOutputs())
	}
	// A read has no outputs, and has the public key in the config.
	read := must(c.Integrations().GetIntegration(ctx, integrationsv1.GetIntegrationRequest_builder{IntegrationId: in.GetId()}.Build())).GetIntegration()
	if read.HasOutputs() || read.GetConfig().GetSnowflake().GetKeyPair().GetPublicKey() != fakeapi.FakePublicKey {
		t.Errorf("read = %v, want no outputs and the public key in the config", read)
	}
	// An update does not make a new key pair.
	upd := must(c.Integrations().UpdateIntegration(ctx, integrationsv1.UpdateIntegrationRequest_builder{
		IntegrationId: in.GetId(),
		Config:        snowflakeConfig(integrationsv1.SnowflakeCloudConf_builder{Warehouse: proto.String("W")}.Build()),
	}.Build())).GetIntegration()
	if upd.HasOutputs() {
		t.Errorf("update outputs = %v, want none", upd.GetOutputs())
	}
}
