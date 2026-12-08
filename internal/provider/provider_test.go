package provider

import (
	"context"
	"testing"

	ownersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/owners/v1"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
)

// testAccProtoV6ProviderFactories starts the provider in-process for acceptance tests.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"quality": providerserver.NewProtocol6WithError(New("test")()),
}

func TestProviderSchema(t *testing.T) {
	if _, err := testAccProtoV6ProviderFactories["quality"](); err != nil {
		t.Fatal(err)
	}
}

// nullConfig returns a provider block with every attribute null.
func nullConfig(s schema.Schema) tfsdk.Config {
	typ := s.Type().TerraformType(context.Background()).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	return tfsdk.Config{Schema: s, Raw: tftypes.NewValue(typ, vals)}
}

func TestProviderConfiguresWithFakeAPI(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutOwner(&ownersv1.Owner{Id: "o1", Title: "Finance"})
	// A token in the environment must not matter: the provider refuses it otherwise.
	t.Setenv("QUALITY_TOKEN", "ignored")
	ctx := context.Background()

	p := NewWithClient("test", c)()
	var schemaResp provider.SchemaResponse
	p.Schema(ctx, provider.SchemaRequest{}, &schemaResp)

	var resp provider.ConfigureResponse
	p.Configure(ctx, provider.ConfigureRequest{Config: nullConfig(schemaResp.Schema)}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Configure: %v", resp.Diagnostics)
	}
	got, ok := resp.ResourceData.(*client.Client)
	if !ok || got != c || resp.DataSourceData != c {
		t.Fatalf("ResourceData = %v, DataSourceData = %v, want the fake client", resp.ResourceData, resp.DataSourceData)
	}
	owners, err := got.Owners().BatchGetOwners(ctx, &ownersv1.BatchGetOwnersRequest{Ids: []string{"o1"}})
	if err != nil || owners.Owners["o1"].GetTitle() != "Finance" {
		t.Fatalf("BatchGetOwners = %v, %v", owners, err)
	}

	// The same configuration through the protocol server, as OpenTofu sends it.
	server, err := providerserver.NewProtocol6WithError(NewWithClient("test", c)())()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{}); err != nil {
		t.Fatal(err)
	}
	cfg := nullConfig(schemaResp.Schema)
	dv, err := tfprotov6.NewDynamicValue(cfg.Raw.Type(), cfg.Raw)
	if err != nil {
		t.Fatal(err)
	}
	protoResp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &dv})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range protoResp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("ConfigureProvider: %s: %s", d.Summary, d.Detail)
		}
	}
}
