package common

import (
	"context"
	"fmt"
	"sync"
	"time"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/queries/v1/queriesv1grpc"
	queriesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/queries/v1"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"google.golang.org/grpc"
)

// ResolverQLTranslator returns the comparison key of a ResolverQL text. Two
// texts with the same key select the same assets. It returns "" if the text
// has no key.
type ResolverQLTranslator func(ctx context.Context, text string) (string, error)

// NewResolverQLTranslator returns a translator that calls TranslateResolverQl
// of synq.queries.v1.QueriesService. The key is the compiled query in a
// normal form (resolverQLKey).
func NewResolverQLTranslator(conn grpc.ClientConnInterface) ResolverQLTranslator {
	qc := queriesv1grpc.NewQueriesServiceClient(conn)
	return func(ctx context.Context, text string) (string, error) {
		resp, err := qc.TranslateResolverQl(ctx, queriesv1.TranslateResolverQlRequest_builder{ResolverQl: text}.Build())
		if err != nil {
			return "", err
		}
		return resolverQLKey(resp)
	}
}

// The semantic equality of the framework gets only the context of the request,
// and the schema types exist before Configure runs. So the translator is a
// package-level hook: the provider Configure calls SetResolverQLTranslator.
// OpenTofu and Terraform start one provider process for each provider
// configuration, so one hook in each process is sufficient.
var (
	translatorMu sync.RWMutex
	translator   ResolverQLTranslator
	rendered     = map[string]string{}
)

// translateTimeout limits one TranslateResolverQl call in the semantic
// equality check.
const translateTimeout = 15 * time.Second

// SetResolverQLTranslator sets the translator of the semantic equality check
// and clears the cache of rendered texts. Nil disables the check: the values
// then compare as plain strings.
func SetResolverQLTranslator(t ResolverQLTranslator) {
	translatorMu.Lock()
	defer translatorMu.Unlock()
	translator = t
	rendered = map[string]string{}
}

// renderResolverQL returns the key of text, from the cache or from
// the translator.
func renderResolverQL(ctx context.Context, text string) (string, error) {
	translatorMu.RLock()
	t := translator
	r, ok := rendered[text]
	translatorMu.RUnlock()
	if ok {
		return r, nil
	}
	if t == nil {
		return "", fmt.Errorf("no ResolverQL translator")
	}
	ctx, cancel := context.WithTimeout(ctx, translateTimeout)
	defer cancel()
	r, err := t(ctx, text)
	if err != nil {
		return "", err
	}
	translatorMu.Lock()
	rendered[text] = r
	translatorMu.Unlock()
	return r, nil
}

// ResolverQLEqual tells if two ResolverQL texts select the same assets: equal
// texts, or equal keys of the translator. If the translation fails, or a text has no
// key, it compares the plain texts.
func ResolverQLEqual(ctx context.Context, a, b string) bool {
	if a == b {
		return true
	}
	ra, err := renderResolverQL(ctx, a)
	if err != nil {
		tflog.Debug(ctx, "ResolverQL translation failed, plain string comparison", map[string]any{"error": err.Error()})
		return false
	}
	rb, err := renderResolverQL(ctx, b)
	if err != nil {
		tflog.Debug(ctx, "ResolverQL translation failed, plain string comparison", map[string]any{"error": err.Error()})
		return false
	}
	return ra != "" && ra == rb
}

var (
	_ basetypes.StringTypable                    = ResolverQLType{}
	_ basetypes.StringValuableWithSemanticEquals = ResolverQLValue{}
)

// ResolverQLType is the custom type of a resolver_ql attribute. Its values
// have semantic equality through TranslateResolverQl.
type ResolverQLType struct {
	basetypes.StringType
}

func (t ResolverQLType) Equal(o attr.Type) bool {
	other, ok := o.(ResolverQLType)
	return ok && t.StringType.Equal(other.StringType)
}

func (ResolverQLType) String() string { return "common.ResolverQLType" }

func (ResolverQLType) ValueFromString(_ context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return ResolverQLValue{StringValue: in}, nil
}

func (t ResolverQLType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	v, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}
	sv, ok := v.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", v)
	}
	return ResolverQLValue{StringValue: sv}, nil
}

func (ResolverQLType) ValueType(context.Context) attr.Value { return ResolverQLValue{} }

// ResolverQLValue is a value of ResolverQLType.
type ResolverQLValue struct {
	basetypes.StringValue
}

// NewResolverQLValue returns a known value.
func NewResolverQLValue(s string) ResolverQLValue {
	return ResolverQLValue{StringValue: basetypes.NewStringValue(s)}
}

// NewResolverQLNull returns a null value.
func NewResolverQLNull() ResolverQLValue {
	return ResolverQLValue{StringValue: basetypes.NewStringNull()}
}

func (v ResolverQLValue) Equal(o attr.Value) bool {
	other, ok := o.(ResolverQLValue)
	return ok && v.StringValue.Equal(other.StringValue)
}

func (ResolverQLValue) Type(context.Context) attr.Type { return ResolverQLType{} }

// StringSemanticEquals compares the keys of the translator. It never adds an error:
// if the translation fails, the values compare as plain strings.
func (v ResolverQLValue) StringSemanticEquals(ctx context.Context, newValuable basetypes.StringValuable) (bool, diag.Diagnostics) {
	nv, ok := newValuable.(ResolverQLValue)
	if !ok {
		return false, nil
	}
	if v.IsNull() || v.IsUnknown() || nv.IsNull() || nv.IsUnknown() {
		return v.Equal(nv), nil
	}
	return ResolverQLEqual(ctx, v.ValueString(), nv.ValueString()), nil
}
