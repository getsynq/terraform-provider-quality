// Package protoschema reads proto descriptors for the schema generator: the
// required fields, the oneofs, the enum values and the comments.
//
// It reads the buf.validate options only to find the fields that a user must
// set. It does not copy an API rule into the provider.
package protoschema

import (
	"regexp"
	"strings"

	"buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go/buf/validate"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

// FieldRules returns the buf.validate rules of a field, or nil.
func FieldRules(fd protoreflect.FieldDescriptor) *validate.FieldRules {
	opts, ok := fd.Options().(*descriptorpb.FieldOptions)
	if !ok || opts == nil || !proto.HasExtension(opts, validate.E_Field) {
		return nil
	}
	rules, _ := proto.GetExtension(opts, validate.E_Field).(*validate.FieldRules)
	return rules
}

// Required tells if a user must set the field:
//
//   - A field with `required: true` is required.
//   - A field with `ignore: IGNORE_IF_ZERO_VALUE` or `IGNORE_ALWAYS` is never required.
//   - A field in a message-level oneof rule is never required.
//   - A field with presence (a message, a oneof member, a proto3 optional) is
//     checked only when it is set. Only `required: true` makes it required.
//   - Other fields are required if a rule rejects their zero value.
func Required(fd protoreflect.FieldDescriptor) bool {
	rules := FieldRules(fd)
	if rules == nil {
		return false
	}
	switch rules.GetIgnore() {
	case validate.Ignore_IGNORE_IF_ZERO_VALUE, validate.Ignore_IGNORE_ALWAYS:
		return false
	}
	if inMessageOneof(fd) {
		return false
	}
	if rules.GetRequired() {
		return true
	}
	if fd.HasPresence() {
		return false
	}
	return RejectsZero(fd, rules)
}

// RejectsZero tells if a rule of the field rejects the zero value of the field.
// CEL expressions are not read.
func RejectsZero(fd protoreflect.FieldDescriptor, rules *validate.FieldRules) bool {
	switch {
	case fd.IsList():
		return rules.GetRepeated().GetMinItems() > 0
	case fd.IsMap():
		return rules.GetMap().GetMinPairs() > 0
	}
	m := rules.ProtoReflect()
	od := m.Descriptor().Oneofs().ByName("type")
	if od == nil {
		return false
	}
	set := m.WhichOneof(od)
	if set == nil || set.Message() == nil {
		return false
	}
	return scalarRejectsZero(m.Get(set).Message())
}

// scalarRejectsZero reads the rules of one scalar type (StringRules,
// Int32Rules, EnumRules and so on) through reflection, as they share field names.
func scalarRejectsZero(rm protoreflect.Message) bool {
	fields := rm.Descriptor().Fields()
	has := func(name string) (protoreflect.FieldDescriptor, bool) {
		fd := fields.ByName(protoreflect.Name(name))
		if fd == nil {
			return nil, false
		}
		return fd, rm.Has(fd)
	}
	isZero := func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		return v.Equal(fd.Default()) || isZeroValue(v)
	}

	if fd, ok := has("const"); ok && !isZero(fd, rm.Get(fd)) {
		return true
	}
	if fd, ok := has("in"); ok {
		list := rm.Get(fd).List()
		found := false
		for i := 0; i < list.Len(); i++ {
			if isZero(fd, list.Get(i)) {
				found = true
			}
		}
		if !found {
			return true
		}
	}
	if fd, ok := has("not_in"); ok {
		list := rm.Get(fd).List()
		for i := 0; i < list.Len(); i++ {
			if isZero(fd, list.Get(i)) {
				return true
			}
		}
	}
	for _, name := range []string{"len", "min_len", "len_bytes", "min_bytes"} {
		if fd, ok := has(name); ok && rm.Get(fd).Uint() > 0 {
			return true
		}
	}
	for _, name := range []string{"prefix", "suffix", "contains"} {
		if fd, ok := has(name); ok && !isZeroValue(rm.Get(fd)) {
			return true
		}
	}
	if fd, ok := has("pattern"); ok {
		re, err := regexp.Compile(rm.Get(fd).String())
		if err == nil && !re.MatchString("") {
			return true
		}
	}
	if od := rm.Descriptor().Oneofs().ByName("well_known"); od != nil {
		if fd := rm.WhichOneof(od); fd != nil {
			if fd.Kind() == protoreflect.BoolKind {
				if rm.Get(fd).Bool() {
					return true
				}
			} else if fd.Name() == "well_known_regex" {
				// A header name cannot be empty. A header value can.
				if validate.KnownRegex(rm.Get(fd).Enum()) == validate.KnownRegex_KNOWN_REGEX_HTTP_HEADER_NAME {
					return true
				}
			}
		}
	}
	return numericRejectsZero(rm)
}

// numericRejectsZero reads the gt, gte, lt and lte rules. If the lower bound is
// above the upper bound, the rules give an exclusive range.
func numericRejectsZero(rm protoreflect.Message) bool {
	lowOK, lowSet, low := bound(rm, "greater_than")
	highOK, highSet, high := bound(rm, "less_than")
	switch {
	case lowSet && highSet && low > high:
		return !lowOK && !highOK
	case lowSet && highSet:
		return !lowOK || !highOK
	case lowSet:
		return !lowOK
	case highSet:
		return !highOK
	}
	return false
}

// bound returns if zero passes the bound of the oneof, if the bound is set,
// and the bound as a float.
func bound(rm protoreflect.Message, oneof string) (zeroOK, set bool, value float64) {
	od := rm.Descriptor().Oneofs().ByName(protoreflect.Name(oneof))
	if od == nil {
		return false, false, 0
	}
	fd := rm.WhichOneof(od)
	if fd == nil {
		return false, false, 0
	}
	v := rm.Get(fd)
	var f float64
	switch fd.Kind() {
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		f = v.Float()
	case protoreflect.Uint32Kind, protoreflect.Uint64Kind, protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
		f = float64(v.Uint())
	case protoreflect.Int32Kind, protoreflect.Int64Kind, protoreflect.Sint32Kind, protoreflect.Sint64Kind,
		protoreflect.Sfixed32Kind, protoreflect.Sfixed64Kind:
		f = float64(v.Int())
	default:
		// Duration and timestamp bounds are messages. Those fields have presence.
		return false, false, 0
	}
	switch fd.Name() {
	case "gt":
		return 0 > f, true, f
	case "gte":
		return 0 >= f, true, f
	case "lt":
		return 0 < f, true, f
	case "lte":
		return 0 <= f, true, f
	}
	return false, false, 0
}

func isZeroValue(v protoreflect.Value) bool {
	switch x := v.Interface().(type) {
	case bool:
		return !x
	case int32:
		return x == 0
	case int64:
		return x == 0
	case uint32:
		return x == 0
	case uint64:
		return x == 0
	case float32:
		return x == 0
	case float64:
		return x == 0
	case string:
		return x == ""
	case []byte:
		return len(x) == 0
	case protoreflect.EnumNumber:
		return x == 0
	}
	return false
}

// OneofRequired tells if exactly one member of the oneof must be set.
func OneofRequired(od protoreflect.OneofDescriptor) bool {
	opts, ok := od.Options().(*descriptorpb.OneofOptions)
	if !ok || opts == nil || !proto.HasExtension(opts, validate.E_Oneof) {
		return false
	}
	rules, _ := proto.GetExtension(opts, validate.E_Oneof).(*validate.OneofRules)
	return rules.GetRequired()
}

// MessageOneof is a `(buf.validate.message).oneof` rule: a group of fields of
// which at most one, or exactly one if Required, is set.
type MessageOneof struct {
	Fields   []protoreflect.FieldDescriptor
	Required bool
}

// MessageOneofs returns the message-level oneof rules of a message.
func MessageOneofs(md protoreflect.MessageDescriptor) []MessageOneof {
	opts, ok := md.Options().(*descriptorpb.MessageOptions)
	if !ok || opts == nil || !proto.HasExtension(opts, validate.E_Message) {
		return nil
	}
	rules, _ := proto.GetExtension(opts, validate.E_Message).(*validate.MessageRules)
	var out []MessageOneof
	for _, rule := range rules.GetOneof() {
		mo := MessageOneof{Required: rule.GetRequired()}
		for _, name := range rule.GetFields() {
			if fd := md.Fields().ByName(protoreflect.Name(name)); fd != nil {
				mo.Fields = append(mo.Fields, fd)
			}
		}
		out = append(out, mo)
	}
	return out
}

func inMessageOneof(fd protoreflect.FieldDescriptor) bool {
	md, ok := fd.Parent().(protoreflect.MessageDescriptor)
	if !ok {
		return false
	}
	for _, mo := range MessageOneofs(md) {
		for _, f := range mo.Fields {
			if f.Name() == fd.Name() {
				return true
			}
		}
	}
	return false
}

// Comment joins the leading and the trailing comment of an element into one
// description. It removes the comment markers and the `buf:lint` lines. Lines
// of one paragraph become one line. A list item stays on its own line.
func Comment(leading, trailing string) string {
	var paragraphs []string
	for _, c := range []string{leading, trailing} {
		if p := cleanComment(c); p != "" {
			paragraphs = append(paragraphs, p)
		}
	}
	return strings.Join(paragraphs, "\n\n")
}

var listItem = regexp.MustCompile(`^([-*+]|\d+[.)])\s`)

func cleanComment(c string) string {
	var out []string
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.Join(cur, " "))
			cur = nil
		}
	}
	blank := false
	for _, raw := range strings.Split(c, "\n") {
		line := strings.TrimSpace(raw)
		line = strings.TrimSpace(strings.TrimPrefix(line, "//"))
		if strings.HasPrefix(line, "buf:lint") {
			continue
		}
		if line == "" {
			flush()
			blank = true
			continue
		}
		if listItem.MatchString(line) {
			flush()
			if blank && len(out) > 0 {
				out = append(out, "")
			}
			blank = false
			cur = append(cur, line)
			continue
		}
		if blank && len(out) > 0 {
			out = append(out, "")
		}
		blank = false
		cur = append(cur, line)
	}
	flush()
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// oldProductName is in some enum value names. EnumValues leaves them out.
const oldProductName = "SYNQ"

// EnumValues returns the names of the values of an enum. It leaves out a zero
// value whose name ends with `_UNSPECIFIED`, and each value with oldProductName.
func EnumValues(ed protoreflect.EnumDescriptor) []string {
	var out []string
	values := ed.Values()
	for i := 0; i < values.Len(); i++ {
		v := values.Get(i)
		if v.Number() == 0 && strings.HasSuffix(string(v.Name()), "_UNSPECIFIED") {
			continue
		}
		// A value with the old product name in it is not for users, and the
		// docs do not show that name. The value stays valid, as an enum
		// attribute has no OneOf validator.
		if strings.Contains(string(v.Name()), oldProductName) {
			continue
		}
		out = append(out, string(v.Name()))
	}
	return out
}
