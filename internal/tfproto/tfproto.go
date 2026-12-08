// Package tfproto holds the conversions between attribute values and proto
// values that the generated code in internal/generated uses.
//
// A conversion fails only if the value does not fit the proto type, for example
// a number that is too large for an int32 or an enum value that this provider
// version does not know. It does not check an API rule.
package tfproto

import (
	"encoding/base64"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Int32 converts a number to an int32.
func Int32(p path.Path, v types.Int64) (int32, diag.Diagnostics) {
	n := v.ValueInt64()
	if n < math.MinInt32 || n > math.MaxInt32 {
		return 0, outOfRange(p, n, "int32")
	}
	return int32(n), nil
}

// Uint32 converts a number to a uint32.
func Uint32(p path.Path, v types.Int64) (uint32, diag.Diagnostics) {
	n := v.ValueInt64()
	if n < 0 || n > math.MaxUint32 {
		return 0, outOfRange(p, n, "uint32")
	}
	return uint32(n), nil
}

// Uint64 converts a number to a uint64.
func Uint64(p path.Path, v types.Int64) (uint64, diag.Diagnostics) {
	n := v.ValueInt64()
	if n < 0 {
		return 0, outOfRange(p, n, "uint64")
	}
	return uint64(n), nil
}

func outOfRange(p path.Path, n int64, typ string) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.AddAttributeError(p, "Number out of range",
		fmt.Sprintf("The value %d does not fit the API type %s. Set a smaller value.", n, typ))
	return diags
}

// Bytes decodes a base64 string.
func Bytes(p path.Path, v types.String) ([]byte, diag.Diagnostics) {
	b, err := base64.StdEncoding.DecodeString(v.ValueString())
	if err != nil {
		var diags diag.Diagnostics
		diags.AddAttributeError(p, "Value is not base64",
			fmt.Sprintf("The value must be a base64 string: %s.", err))
		return nil, diags
	}
	return b, nil
}

// FromBytes encodes bytes as a base64 string.
func FromBytes(b []byte) types.String {
	return types.StringValue(base64.StdEncoding.EncodeToString(b))
}

// Enum converts the name of an enum value to its number.
func Enum[E ~int32](p path.Path, v types.String, values map[string]int32) (E, diag.Diagnostics) {
	n, ok := values[v.ValueString()]
	if !ok {
		names := make([]string, 0, len(values))
		for name := range values {
			names = append(names, name)
		}
		sort.Strings(names)
		var diags diag.Diagnostics
		diags.AddAttributeError(p, "Unknown value",
			fmt.Sprintf("This provider version does not know the value %q. Known values: %s. "+
				"If the API accepts the value, upgrade the provider.",
				v.ValueString(), strings.Join(names, ", ")))
		return 0, diags
	}
	return E(n), nil
}

// Timestamp converts an RFC 3339 value to a timestamp.
func Timestamp(p path.Path, v timetypes.RFC3339) (*timestamppb.Timestamp, diag.Diagnostics) {
	t, diags := v.ValueRFC3339Time()
	if diags.HasError() {
		return nil, diags
	}
	return timestamppb.New(t), nil
}

// FromTimestamp converts a timestamp to an RFC 3339 value. A nil timestamp
// gives a null value.
func FromTimestamp(ts *timestamppb.Timestamp) timetypes.RFC3339 {
	if ts == nil {
		return timetypes.NewRFC3339Null()
	}
	return timetypes.NewRFC3339TimeValue(ts.AsTime())
}

// Duration converts a Go duration string to a duration.
func Duration(p path.Path, v timetypes.GoDuration) (*durationpb.Duration, diag.Diagnostics) {
	d, diags := v.ValueGoDuration()
	if diags.HasError() {
		return nil, diags
	}
	return durationpb.New(d), nil
}

// FromDuration converts a duration to a Go duration string. A nil duration
// gives a null value.
func FromDuration(d *durationpb.Duration) timetypes.GoDuration {
	if d == nil {
		return timetypes.NewGoDurationNull()
	}
	return timetypes.NewGoDurationValue(d.AsDuration())
}

// Struct converts a JSON object to a Struct.
func Struct(p path.Path, v jsontypes.Normalized) (*structpb.Struct, diag.Diagnostics) {
	s := &structpb.Struct{}
	if err := protojson.Unmarshal([]byte(v.ValueString()), s); err != nil {
		return nil, notJSON(p, "a JSON object", err)
	}
	return s, nil
}

// Value converts a JSON value to a Value.
func Value(p path.Path, v jsontypes.Normalized) (*structpb.Value, diag.Diagnostics) {
	s := &structpb.Value{}
	if err := protojson.Unmarshal([]byte(v.ValueString()), s); err != nil {
		return nil, notJSON(p, "a JSON value", err)
	}
	return s, nil
}

func notJSON(p path.Path, what string, err error) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.AddAttributeError(p, "Value is not JSON",
		fmt.Sprintf("The value must be %s: %s.", what, err))
	return diags
}

// FromStruct converts a Struct to a JSON object. A nil Struct gives a null
// value.
func FromStruct(s *structpb.Struct) (jsontypes.Normalized, diag.Diagnostics) {
	if s == nil {
		return jsontypes.NewNormalizedNull(), nil
	}
	return fromJSON(protojson.Marshal(s))
}

// FromValue converts a Value to a JSON value. A nil Value gives a null value.
func FromValue(v *structpb.Value) (jsontypes.Normalized, diag.Diagnostics) {
	if v == nil {
		return jsontypes.NewNormalizedNull(), nil
	}
	return fromJSON(protojson.Marshal(v))
}

func fromJSON(b []byte, err error) (jsontypes.Normalized, diag.Diagnostics) {
	if err != nil {
		var diags diag.Diagnostics
		diags.AddError("Cannot encode the API value as JSON", err.Error())
		return jsontypes.NewNormalizedNull(), diags
	}
	return jsontypes.NewNormalizedValue(string(b)), nil
}

// ListToProto converts each element of a list. The list must be known and not
// null.
func ListToProto[T any](p path.Path, l types.List, conv func(path.Path, attr.Value) (T, diag.Diagnostics)) ([]T, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := l.Elements()
	out := make([]T, 0, len(elems))
	for i, e := range elems {
		v, d := conv(p.AtListIndex(i), e)
		diags.Append(d...)
		out = append(out, v)
	}
	return out, diags
}

// MapToProto converts each element of a map. The map must be known and not
// null.
func MapToProto[T any](p path.Path, m types.Map, conv func(path.Path, attr.Value) (T, diag.Diagnostics)) (map[string]T, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := m.Elements()
	out := make(map[string]T, len(elems))
	for k, e := range elems {
		v, d := conv(p.AtMapKey(k), e)
		diags.Append(d...)
		out[k] = v
	}
	return out, diags
}

// ListFromProto converts each element of a slice. An empty slice gives an
// empty list.
func ListFromProto[T any](elemType attr.Type, s []T, conv func(T) (attr.Value, diag.Diagnostics)) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := make([]attr.Value, 0, len(s))
	for _, x := range s {
		v, d := conv(x)
		diags.Append(d...)
		elems = append(elems, v)
	}
	if diags.HasError() {
		return types.ListNull(elemType), diags
	}
	l, d := types.ListValue(elemType, elems)
	diags.Append(d...)
	return l, diags
}

// MapFromProto converts each element of a map. An empty map gives an empty
// map value.
func MapFromProto[T any](elemType attr.Type, m map[string]T, conv func(T) (attr.Value, diag.Diagnostics)) (types.Map, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := make(map[string]attr.Value, len(m))
	for k, x := range m {
		v, d := conv(x)
		diags.Append(d...)
		elems[k] = v
	}
	if diags.HasError() {
		return types.MapNull(elemType), diags
	}
	out, d := types.MapValue(elemType, elems)
	diags.Append(d...)
	return out, diags
}

// Elem adapts a conversion of one value type to the element conversion of
// ListToProto and MapToProto.
func Elem[V attr.Value, T any](conv func(path.Path, V) (T, diag.Diagnostics)) func(path.Path, attr.Value) (T, diag.Diagnostics) {
	return func(p path.Path, v attr.Value) (T, diag.Diagnostics) {
		typed, ok := v.(V)
		if !ok {
			var zero T
			var diags diag.Diagnostics
			diags.AddAttributeError(p, "Unexpected value type",
				fmt.Sprintf("The provider expected %T and got %T. This is a bug in the provider.", typed, v))
			return zero, diags
		}
		return conv(p, typed)
	}
}
