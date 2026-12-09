package acctest

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/provider"
)

// PlanCreate plans the create of a resource of the type with the
// configuration and returns the diagnostics of the plan. It talks to the
// provider over the plugin protocol, so a test can see the warnings, which
// terraform-plugin-testing does not show.
//
// config holds the attributes that the configuration sets: a string, a bool,
// a map[string]any for a nested object, a []any for a list, or Unknown. Each
// other attribute is null.
func PlanCreate(t *testing.T, c *client.Client, typeName string, config map[string]any) []*tfprotov6.Diagnostic {
	t.Helper()
	return planChange(t, c, typeName, nil, config)
}

// PlanUpdate plans the update of a resource of the type from the prior state
// to the configuration, and returns the diagnostics of the plan. prior holds
// the attributes of the state, in the form of the config of PlanCreate. The
// proposed new state is prior, with each top-level attribute of config in
// its place.
func PlanUpdate(t *testing.T, c *client.Client, typeName string, prior, config map[string]any) []*tfprotov6.Diagnostic {
	t.Helper()
	return planChange(t, c, typeName, prior, config)
}

func planChange(t *testing.T, c *client.Client, typeName string, prior, config map[string]any) []*tfprotov6.Diagnostic {
	t.Helper()
	ctx := context.Background()
	srv, err := providerserver.NewProtocol6WithError(provider.NewWithClient("test", c)())()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := srv.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	providerType := schemas.Provider.ValueType()
	emptyConfig, err := build(providerType, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	providerConfig := mustDynamic(t, providerType, emptyConfig)
	cfgResp, err := srv.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &providerConfig})
	if err != nil || hasError(cfgResp.Diagnostics) {
		t.Fatalf("configure the provider: %v %s", err, describe(cfgResp.Diagnostics))
	}
	s, ok := schemas.ResourceSchemas[typeName]
	if !ok {
		t.Fatalf("no resource type %q", typeName)
	}
	typ := s.ValueType()
	value, err := build(typ, config)
	if err != nil {
		t.Fatal(err)
	}
	cfg := mustDynamic(t, typ, value)
	priorState := mustDynamic(t, typ, nullOf(typ))
	proposed := cfg
	if prior != nil {
		priorValue, err := build(typ, prior)
		if err != nil {
			t.Fatal(err)
		}
		priorState = mustDynamic(t, typ, priorValue)
		merged := map[string]any{}
		for k, v := range prior {
			merged[k] = v
		}
		for k, v := range config {
			merged[k] = v
		}
		proposedValue, err := build(typ, merged)
		if err != nil {
			t.Fatal(err)
		}
		proposed = mustDynamic(t, typ, proposedValue)
	}
	resp, err := srv.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         typeName,
		PriorState:       &priorState,
		ProposedNewState: &proposed,
		Config:           &cfg,
	})
	if err != nil {
		t.Fatal(err)
	}
	return resp.Diagnostics
}

// Warnings returns the warnings of diags. An error fails t.
func Warnings(t *testing.T, diags []*tfprotov6.Diagnostic) []*tfprotov6.Diagnostic {
	t.Helper()
	var out []*tfprotov6.Diagnostic
	for _, d := range diags {
		switch d.Severity {
		case tfprotov6.DiagnosticSeverityError:
			t.Errorf("unexpected error: %s: %s", d.Summary, d.Detail)
		case tfprotov6.DiagnosticSeverityWarning:
			out = append(out, d)
		}
	}
	return out
}

func describe(diags []*tfprotov6.Diagnostic) string {
	s := ""
	for _, d := range diags {
		s += fmt.Sprintf("\n%s: %s: %s", d.Severity, d.Summary, d.Detail)
	}
	return s
}

func hasError(diags []*tfprotov6.Diagnostic) bool {
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			return true
		}
	}
	return false
}

func mustDynamic(t *testing.T, typ tftypes.Type, v tftypes.Value) tfprotov6.DynamicValue {
	t.Helper()
	dv, err := tfprotov6.NewDynamicValue(typ, v)
	if err != nil {
		t.Fatal(err)
	}
	return dv
}

func nullOf(typ tftypes.Type) tftypes.Value {
	return tftypes.NewValue(typ, nil)
}

// Unknown is a value of PlanCreate that is unknown, as a reference to an
// attribute that the same plan creates.
var Unknown = unknown{}

type unknown struct{}

// build makes a value of typ from v. A nil v is null.
func build(typ tftypes.Type, v any) (tftypes.Value, error) {
	if v == nil {
		return nullOf(typ), nil
	}
	if v == Unknown {
		return tftypes.NewValue(typ, tftypes.UnknownValue), nil
	}
	switch {
	case typ.Is(tftypes.Object{}):
		ot := typ.(tftypes.Object)
		m, ok := v.(map[string]any)
		if !ok {
			return tftypes.Value{}, fmt.Errorf("want a map for %s, got %T", typ, v)
		}
		attrs := map[string]tftypes.Value{}
		for name, at := range ot.AttributeTypes {
			val, err := build(at, m[name])
			if err != nil {
				return tftypes.Value{}, fmt.Errorf("%s: %w", name, err)
			}
			attrs[name] = val
		}
		for name := range m {
			if _, ok := ot.AttributeTypes[name]; !ok {
				return tftypes.Value{}, fmt.Errorf("unknown attribute %q", name)
			}
		}
		return tftypes.NewValue(ot, attrs), nil
	case typ.Is(tftypes.List{}):
		lt := typ.(tftypes.List)
		items, ok := v.([]any)
		if !ok {
			return tftypes.Value{}, fmt.Errorf("want a list for %s, got %T", typ, v)
		}
		vals := make([]tftypes.Value, len(items))
		for i, it := range items {
			val, err := build(lt.ElementType, it)
			if err != nil {
				return tftypes.Value{}, err
			}
			vals[i] = val
		}
		return tftypes.NewValue(lt, vals), nil
	default:
		return tftypes.NewValue(typ, v), nil
	}
}
