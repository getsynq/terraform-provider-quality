package main

import (
	"fmt"
	"sort"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/getsynq/terraform-provider-quality/internal/protoschema"
)

// Kind is the attribute type of a value, or of each element of a list or map.
type Kind int

const (
	KindString Kind = iota
	KindBool
	KindInt64
	KindFloat64
	KindBytes
	KindEnum
	KindTimestamp
	KindDuration
	KindStruct
	KindValue
	KindObject
)

// Collection tells if the attribute is a single value, a list or a map.
type Collection int

const (
	CollNone Collection = iota
	CollList
	CollMap
)

// Side is the proto field of an attribute on the upsert side or on the read
// side.
type Side struct {
	// Field is the field of the message.
	Field *protogen.Field
	// Inner is the one field of the message of Field, if the attribute is
	// flattened.
	Inner *protogen.Field
}

// Value is the field that holds the value: Inner if set, else Field.
func (s *Side) Value() *protogen.Field {
	if s.Inner != nil {
		return s.Inner
	}
	return s.Field
}

// Group is a oneof: a group of attributes of which at most one, or exactly one
// if Required, is set.
type Group struct {
	Names    []string
	Required bool
}

// Attr is one attribute of an object.
type Attr struct {
	Name   string
	GoName string
	Path   string
	Desc   string

	Kind Kind
	Coll Collection
	// Elem is the proto field that holds one value. For a map it is the value
	// field of the map entry.
	Elem   *protogen.Field
	Object *Object

	Required bool
	Optional bool
	Computed bool
	// Default tells if the attribute has the zero value of its type as default.
	Default  bool
	UseState bool
	// KeepStored tells if the attribute is below a keep_stored_below path.
	// Its plan modifier is common.KeepStored, not UseStateForUnknown: the plan
	// keeps a stored null only if the object above it is in the state.
	KeepStored bool
	Replace    bool
	// ZeroIsNull tells if a zero value on read gives null.
	ZeroIsNull bool
	// WriteOnly tells if the attribute is the `<field>_wo` attribute of a
	// secret field. It has no read side.
	WriteOnly bool
	// VersionOf is the `<field>_wo` attribute of a `<field>_wo_version`
	// attribute. That attribute has no proto field.
	VersionOf *Attr

	Write *Side
	Read  *Side

	Group *Group

	// Custom is the custom type of a string attribute, or nil.
	Custom *CustomType
}

// CustomType is a custom string type of the framework. The value type has
// the methods of basetypes.StringValue.
type CustomType struct {
	// Import is the Go import path of the package of the type.
	Import string
	// Type is the attr.Type, Value the attr.Value, New the constructor of a
	// known value from a string, Null the constructor of a null value.
	Type, Value, New, Null string
}

// customTypes are the names that the custom_type key of tfschema.yaml accepts.
var customTypes = map[string]*CustomType{
	// resolverql compares two ResolverQL texts by their canonical form.
	"resolverql": {
		Import: "github.com/getsynq/terraform-provider-quality/internal/resources/common",
		Type:   "ResolverQLType",
		Value:  "ResolverQLValue",
		New:    "NewResolverQLValue",
		Null:   "NewResolverQLNull",
	},
}

// Object is a message with its attributes. The root object of a resource has
// a different upsert and read message. A nested object has one message.
type Object struct {
	// Name is the Go name base. The model type is Name + "Model". The root has
	// no name.
	Name  string
	Write *protogen.Message
	Read  *protogen.Message
	Desc  string
	Attrs []*Attr
}

// Resource is one resource with all its objects.
type Resource struct {
	Config  ResourceConfig
	Root    *Object
	Objects []*Object
	// WriteOnly are the `<field>_wo` attributes, in the order of the schema.
	WriteOnly []*WriteOnlyAttr
}

// WriteOnlyAttr is one secret field of a resource.
type WriteOnlyAttr struct {
	// Attrs are the attribute names from the top of the resource to the
	// `<field>_wo` attribute.
	Attrs []string
	// Fields are the proto field names from the upsert message to the secret.
	Fields []string
}

type builder struct {
	msgs map[protoreflect.FullName]*protogen.Message

	exclude, computed, useState, required, replace, optComp, flatten, writeOnly *pathSet
	keepStored                                                                  *pathSet
	// collDepth counts the lists and maps above the object that is built.
	collDepth       int
	writeOnlyAttrs  []*WriteOnlyAttr
	readFrom        map[string]string
	readFromUsed    map[string]bool
	customType      map[string]string
	customTypeUsed  map[string]bool
	description     map[string]string
	descriptionUsed map[string]bool

	objects map[protoreflect.FullName]*Object
	paths   map[protoreflect.FullName]string
	names   map[string]protoreflect.FullName
	order   []*Object
	stack   []protoreflect.FullName
}

// BuildResource reads the messages of one resource and applies its config.
func BuildResource(msgs map[protoreflect.FullName]*protogen.Message, rc ResourceConfig) (*Resource, error) {
	write, ok := msgs[protoreflect.FullName(rc.Upsert)]
	if !ok {
		return nil, fmt.Errorf("%s: upsert message %s does not exist", rc.Name, rc.Upsert)
	}
	read, ok := msgs[protoreflect.FullName(rc.Read)]
	if !ok {
		return nil, fmt.Errorf("%s: read message %s does not exist", rc.Name, rc.Read)
	}
	b := &builder{
		msgs:            msgs,
		exclude:         newPathSet("exclude", rc.Exclude),
		computed:        newPathSet("computed", rc.Computed),
		useState:        newPathSet("use_state_for_unknown", rc.UseStateForUnknown),
		required:        newPathSet("required", rc.Required),
		replace:         newPathSet("force_replace", rc.ForceReplace),
		optComp:         newPathSet("optional_computed", rc.OptionalComputed),
		flatten:         newPathSet("flatten", rc.Flatten),
		writeOnly:       newPathSet("write_only", rc.WriteOnly),
		keepStored:      newPathSet("keep_stored_below", rc.KeepStoredBelow),
		readFrom:        rc.ReadFrom,
		readFromUsed:    map[string]bool{},
		customType:      rc.CustomType,
		customTypeUsed:  map[string]bool{},
		description:     rc.Description,
		descriptionUsed: map[string]bool{},
		objects:         map[protoreflect.FullName]*Object{},
		paths:           map[protoreflect.FullName]string{},
		names:           map[string]protoreflect.FullName{},
	}
	root := &Object{Write: write, Read: read, Desc: protoschema.Comment(string(read.Comments.Leading), string(read.Comments.Trailing))}
	b.stack = []protoreflect.FullName{write.Desc.FullName(), read.Desc.FullName()}
	if err := b.buildAttrs(root, ""); err != nil {
		return nil, fmt.Errorf("%s: %w", rc.Name, err)
	}

	var unused []string
	if err := checkWriteOnlyParents(root.Attrs, ""); err != nil {
		return nil, fmt.Errorf("%s: %w", rc.Name, err)
	}

	for _, s := range []*pathSet{b.exclude, b.computed, b.useState, b.required, b.replace, b.optComp, b.flatten, b.writeOnly, b.keepStored} {
		unused = append(unused, s.unused()...)
	}
	for p := range b.readFrom {
		if !b.readFromUsed[p] {
			unused = append(unused, "read_from: "+p)
		}
	}
	for p := range b.customType {
		if !b.customTypeUsed[p] {
			unused = append(unused, "custom_type: "+p)
		}
	}
	for p := range b.description {
		if !b.descriptionUsed[p] {
			unused = append(unused, "description: "+p)
		}
	}
	if len(unused) > 0 {
		sort.Strings(unused)
		return nil, fmt.Errorf("%s: these paths do not exist: %s", rc.Name, strings.Join(unused, ", "))
	}
	return &Resource{Config: rc, Root: root, Objects: b.order, WriteOnly: b.writeOnlyAttrs}, nil
}

// checkWriteOnlyParents fails if a Computed attribute contains a write-only
// attribute. The framework refuses that schema.
func checkWriteOnlyParents(attrs []*Attr, computedParent string) error {
	for _, a := range attrs {
		if a.WriteOnly && computedParent != "" {
			return fmt.Errorf("write_only: %s: the attribute %s above it is Computed", a.Path, computedParent)
		}
		if a.Object != nil {
			next := computedParent
			if next == "" && a.Computed {
				next = a.Path
			}
			if err := checkWriteOnlyParents(a.Object.Attrs, next); err != nil {
				return err
			}
		}
	}
	return nil
}

func join(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

func parent(p string) string {
	if i := strings.LastIndex(p, "."); i >= 0 {
		return p[:i]
	}
	return ""
}

func fieldComment(f *protogen.Field) string {
	return protoschema.Comment(string(f.Comments.Leading), string(f.Comments.Trailing))
}

// buildAttrs makes the attributes of obj from the fields of its upsert and its
// read message.
func (b *builder) buildAttrs(obj *Object, prefix string) error {
	byName := map[string]*Attr{}
	add := func(name, path string) *Attr {
		a := &Attr{Name: name, Path: path}
		byName[name] = a
		obj.Attrs = append(obj.Attrs, a)
		return a
	}

	// The read fields that read_from names are not attributes.
	readTargets := map[string]string{}
	for p, field := range b.readFrom {
		if parent(p) == prefix {
			readTargets[field] = p
		}
	}

	for _, f := range obj.Write.Fields {
		name := string(f.Desc.Name())
		if _, ok := readTargets[name]; ok && obj.Write == obj.Read {
			continue
		}
		p := join(prefix, name)
		if b.exclude.has(p) {
			continue
		}
		if b.writeOnly.has(p) {
			if b.collDepth > 0 {
				return fmt.Errorf("write_only: %s: the field is in a list or a map", p)
			}
			a := add(name+"_wo", p)
			a.GoName = f.GoName + "Wo"
			a.Write = &Side{Field: f}
			a.WriteOnly = true
			v := add(name+"_wo_version", p+"_wo_version")
			v.GoName = f.GoName + "WoVersion"
			v.VersionOf = a
			var attrs []string
			if prefix != "" {
				attrs = strings.Split(prefix, ".")
			}
			b.writeOnlyAttrs = append(b.writeOnlyAttrs, &WriteOnlyAttr{
				Attrs:  append(attrs, name+"_wo"),
				Fields: strings.Split(p, "."),
			})
			continue
		}
		a := add(name, p)
		a.GoName = f.GoName
		a.Write = &Side{Field: f}
	}
	for _, f := range obj.Read.Fields {
		name := string(f.Desc.Name())
		if _, ok := readTargets[name]; ok {
			continue
		}
		p := join(prefix, name)
		if b.exclude.has(p) {
			continue
		}
		// The read message masks a secret. A write-only attribute has no read side.
		if _, ok := b.writeOnly.paths[p]; ok {
			continue
		}
		a, ok := byName[name]
		if !ok {
			a = add(name, p)
			a.GoName = f.GoName
		}
		a.Read = &Side{Field: f}
	}
	for field, p := range readTargets {
		a, ok := byName[p[strings.LastIndex(p, ".")+1:]]
		if !ok {
			return fmt.Errorf("read_from: %s: the attribute does not exist", p)
		}
		var rf *protogen.Field
		for _, f := range obj.Read.Fields {
			if string(f.Desc.Name()) == field {
				rf = f
			}
		}
		if rf == nil {
			return fmt.Errorf("read_from: %s: the read message %s has no field %s", p, obj.Read.Desc.FullName(), field)
		}
		a.Read = &Side{Field: rf}
		b.readFromUsed[p] = true
	}

	for _, a := range obj.Attrs {
		if err := b.finishAttr(a); err != nil {
			return err
		}
	}
	b.groups(obj)
	return nil
}

// groups sets the oneof group of each attribute: the proto oneofs and the
// message-level oneof rules of the upsert message.
func (b *builder) groups(obj *Object) {
	byField := map[protoreflect.Name]*Attr{}
	for _, a := range obj.Attrs {
		if a.Write != nil {
			byField[a.Write.Field.Desc.Name()] = a
		}
	}
	set := func(fields []protoreflect.FieldDescriptor, required bool) {
		g := &Group{Required: required}
		var members []*Attr
		for _, fd := range fields {
			if a, ok := byField[fd.Name()]; ok {
				g.Names = append(g.Names, a.Name)
				members = append(members, a)
			}
		}
		for _, a := range members {
			a.Group = g
		}
	}
	for _, o := range obj.Write.Oneofs {
		if o.Desc.IsSynthetic() {
			continue
		}
		var fields []protoreflect.FieldDescriptor
		for _, f := range o.Fields {
			fields = append(fields, f.Desc)
		}
		set(fields, protoschema.OneofRequired(o.Desc))
	}
	for _, mo := range protoschema.MessageOneofs(obj.Write.Desc) {
		set(mo.Fields, mo.Required)
	}
}

func (b *builder) finishAttr(a *Attr) error {
	p := a.Path

	if a.VersionOf != nil {
		w := a.VersionOf
		a.Kind, a.Optional = KindInt64, true
		a.Desc = "The version of `" + w.Name + "`. The provider sends `" + w.Name + "` on create, and on an update only if this number changed. " +
			"To send `" + w.Name + "` again, for example after a rotation of the secret, change this number."
		return nil
	}

	if b.flatten.has(p) {
		flat := false
		for _, s := range []*Side{a.Write, a.Read} {
			if s != nil && flattenable(s.Field) {
				s.Inner = s.Field.Message.Fields[0]
				flat = true
			}
		}
		if !flat {
			return fmt.Errorf("flatten: %s: the field is not a message with one field of the same name", p)
		}
	}

	// The type comes from each side. The two sides must agree.
	var sig string
	for _, s := range []*Side{a.Write, a.Read} {
		if s == nil {
			continue
		}
		kind, coll, elem, obj, err := b.typeOf(s.Value(), p)
		if err != nil {
			return err
		}
		next := typeSig(kind, coll, elem, obj)
		if sig != "" && sig != next {
			return fmt.Errorf("%s: the upsert type %s and the read type %s differ; exclude, flatten or read_from the field", p, sig, next)
		}
		sig = next
		a.Kind, a.Coll, a.Elem, a.Object = kind, coll, elem, obj
	}

	// Description: the read field comment if it is the same field, else the
	// upsert field comment.
	if a.Read != nil && string(a.Read.Field.Desc.Name()) == a.Name {
		a.Desc = fieldComment(a.Read.Field)
	}
	if a.Desc == "" && a.Write != nil {
		a.Desc = fieldComment(a.Write.Field)
	}
	if a.Desc == "" && a.Object != nil {
		a.Desc = a.Object.Desc
	}
	if d, ok := b.description[p]; ok {
		b.descriptionUsed[p] = true
		if strings.TrimSpace(d) == "" {
			return fmt.Errorf("description: %s: the text is empty", p)
		}
		a.Desc = strings.TrimSpace(d)
	}
	if a.WriteOnly {
		if a.Desc != "" {
			a.Desc += "\n\n"
		}
		a.Desc += "Write-only: OpenTofu does not keep this value in the state or in the plan. It needs OpenTofu 1.11 or Terraform 1.11. " +
			"The provider sends it on create, and on an update only if `" + a.Name + "_version` changed."
	}

	computed := b.computed.has(p)
	useState := b.useState.has(p)
	required := b.required.has(p)
	optComp := b.optComp.has(p)
	a.Replace = b.replace.has(p)

	n := 0
	for _, x := range []bool{computed, required, optComp} {
		if x {
			n++
		}
	}
	if n > 1 {
		return fmt.Errorf("%s: set only one of computed, required and optional_computed", p)
	}

	keep := b.keepStoredAt(p)
	switch {
	case a.WriteOnly:
		if computed || optComp {
			return fmt.Errorf("write_only: %s: a write-only attribute cannot be computed", p)
		}
		a.Required = required || protoschema.Required(a.Write.Field.Desc)
		a.Optional = !a.Required
	case optComp:
		a.Optional, a.Computed, a.UseState = true, true, true
	case computed || a.Write == nil:
		if required {
			return fmt.Errorf("%s: the field is not in the upsert message, so it can only be computed", p)
		}
		a.Computed = true
		a.UseState = useState
	case required || protoschema.Required(a.Write.Field.Desc):
		a.Required = true
	case keep && b.collDepth == 0 && !inOneof(a.Write.Field):
		a.Optional, a.Computed, a.UseState, a.KeepStored = true, true, true, true
	default:
		a.Optional = true
		if !a.Write.Value().Desc.HasPresence() && !inMessageOneof(a.Write.Field) {
			a.Computed, a.Default = true, true
		} else {
			a.ZeroIsNull = true
		}
	}
	if useState && !a.Computed {
		return fmt.Errorf("use_state_for_unknown: %s: the attribute is not computed", p)
	}
	if name, ok := b.customType[p]; ok {
		b.customTypeUsed[p] = true
		ct, known := customTypes[name]
		if !known {
			return fmt.Errorf("custom_type: %s: the generator does not know the custom type %q", p, name)
		}
		if a.Kind != KindString || a.Coll != CollNone {
			return fmt.Errorf("custom_type: %s: the attribute is not a single string", p)
		}
		a.Custom = ct
	}
	return nil
}

// keepStoredAt tells if a keep_stored_below path is above p.
func (b *builder) keepStoredAt(p string) bool {
	found := false
	for q := range b.keepStored.paths {
		if strings.HasPrefix(p, q+".") {
			b.keepStored.has(q)
			found = true
		}
	}
	return found
}

// inOneof tells if the field is in a proto oneof or in a message-level oneof
// rule.
func inOneof(f *protogen.Field) bool {
	if f.Oneof != nil && !f.Oneof.Desc.IsSynthetic() {
		return true
	}
	return inMessageOneof(f)
}

func inMessageOneof(f *protogen.Field) bool {
	for _, mo := range protoschema.MessageOneofs(f.Parent.Desc) {
		for _, fd := range mo.Fields {
			if fd.Name() == f.Desc.Name() {
				return true
			}
		}
	}
	return false
}

func flattenable(f *protogen.Field) bool {
	if f.Desc.Kind() != protoreflect.MessageKind || f.Desc.IsList() || f.Desc.IsMap() {
		return false
	}
	if strings.HasPrefix(string(f.Message.Desc.FullName()), "google.protobuf.") {
		return false
	}
	return len(f.Message.Fields) == 1 && f.Message.Fields[0].Desc.Name() == f.Desc.Name()
}

func typeSig(kind Kind, coll Collection, elem *protogen.Field, obj *Object) string {
	s := fmt.Sprintf("kind%d", kind)
	if elem == nil {
		return s
	}
	switch kind {
	case KindEnum:
		s = string(elem.Enum.Desc.FullName())
	case KindObject:
		s = string(obj.Write.Desc.FullName())
	case KindInt64, KindFloat64:
		s = elem.Desc.Kind().String()
	}
	switch coll {
	case CollList:
		return "list(" + s + ")"
	case CollMap:
		return "map(" + s + ")"
	}
	return s
}

// typeOf maps a proto field to an attribute type.
func (b *builder) typeOf(f *protogen.Field, p string) (Kind, Collection, *protogen.Field, *Object, error) {
	coll := CollNone
	elem := f
	switch {
	case f.Desc.IsMap():
		if f.Message.Fields[0].Desc.Kind() != protoreflect.StringKind {
			return 0, 0, nil, nil, fmt.Errorf("%s: a map key must be a string, not %s; exclude the field", p, f.Message.Fields[0].Desc.Kind())
		}
		coll = CollMap
		elem = f.Message.Fields[1]
	case f.Desc.IsList():
		coll = CollList
	}

	if coll != CollNone {
		b.collDepth++
		defer func() { b.collDepth-- }()
	}

	var kind Kind
	var obj *Object
	switch elem.Desc.Kind() {
	case protoreflect.StringKind:
		kind = KindString
	case protoreflect.BoolKind:
		kind = KindBool
	case protoreflect.Int32Kind, protoreflect.Int64Kind, protoreflect.Sint32Kind, protoreflect.Sint64Kind,
		protoreflect.Sfixed32Kind, protoreflect.Sfixed64Kind, protoreflect.Uint32Kind, protoreflect.Uint64Kind,
		protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
		kind = KindInt64
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		kind = KindFloat64
	case protoreflect.BytesKind:
		kind = KindBytes
	case protoreflect.EnumKind:
		kind = KindEnum
	case protoreflect.MessageKind:
		switch name := elem.Message.Desc.FullName(); name {
		case "google.protobuf.Timestamp":
			kind = KindTimestamp
		case "google.protobuf.Duration":
			kind = KindDuration
		case "google.protobuf.Struct":
			kind = KindStruct
		case "google.protobuf.Value":
			kind = KindValue
		default:
			if strings.HasPrefix(string(name), "google.protobuf.") {
				return 0, 0, nil, nil, fmt.Errorf("%s: the generator cannot map the type %s; exclude the field", p, name)
			}
			o, err := b.buildObject(elem.Message, p)
			if err != nil {
				return 0, 0, nil, nil, err
			}
			kind, obj = KindObject, o
		}
	default:
		return 0, 0, nil, nil, fmt.Errorf("%s: the generator cannot map the kind %s; exclude the field", p, elem.Desc.Kind())
	}
	return kind, coll, elem, obj, nil
}

// buildObject makes the object of a nested message. If the message is already
// built at another path, the two objects must be the same.
func (b *builder) buildObject(m *protogen.Message, p string) (*Object, error) {
	name := m.Desc.FullName()
	for _, s := range b.stack {
		if s == name {
			return nil, fmt.Errorf("%s: the message %s contains itself; exclude the field that closes the cycle", p, name)
		}
	}
	if o, ok := b.objects[name]; ok && b.paths[name] == p {
		return o, nil
	}

	o := &Object{
		Name:  strings.ReplaceAll(m.GoIdent.GoName, "_", ""),
		Write: m,
		Read:  m,
		Desc:  protoschema.Comment(string(m.Comments.Leading), string(m.Comments.Trailing)),
	}
	b.stack = append(b.stack, name)
	err := b.buildAttrs(o, p)
	b.stack = b.stack[:len(b.stack)-1]
	if err != nil {
		return nil, err
	}

	if prev, ok := b.objects[name]; ok {
		if objectSig(prev) != objectSig(o) {
			return nil, fmt.Errorf("%s: the message %s is also at %s with other options; use the same options at both paths", p, name, b.paths[name])
		}
		return prev, nil
	}
	if other, ok := b.names[o.Name]; ok {
		return nil, fmt.Errorf("%s: the messages %s and %s have the same Go name %s", p, other, name, o.Name)
	}
	b.names[o.Name] = name
	b.objects[name] = o
	b.paths[name] = p
	b.order = append(b.order, o)
	return o, nil
}

// objectSig is a text form of everything that the generator writes for an
// object, without the paths.
func objectSig(o *Object) string {
	var sb strings.Builder
	for _, a := range o.Attrs {
		fmt.Fprintf(&sb, "%s:%s:%v%v%v%v%v%v%v%v;", a.Name, typeSig(a.Kind, a.Coll, a.Elem, a.Object),
			a.Required, a.Optional, a.Computed, a.Default, a.UseState, a.Replace, a.ZeroIsNull, a.WriteOnly)
		if a.KeepStored {
			sb.WriteString("keep;")
		}
		if a.Read != nil {
			fmt.Fprintf(&sb, "r=%s;", a.Read.Field.Desc.Name())
		}
		if a.Custom != nil {
			fmt.Fprintf(&sb, "c=%s;", a.Custom.Type)
		}
		if a.Object != nil {
			sb.WriteString("{" + objectSig(a.Object) + "}")
		}
	}
	return sb.String()
}
