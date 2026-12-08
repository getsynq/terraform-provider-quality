package main

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the content of tfschema.yaml.
type Config struct {
	Resources []ResourceConfig `yaml:"resources"`
}

// ResourceConfig maps one resource to its proto messages. Each path is a
// dotted list of attribute names from the top of the resource, for example
// `selection.query.resolver_ql`. A list or a map adds no path element.
type ResourceConfig struct {
	// Name is the resource type name, for example `quality_owner`.
	Name string `yaml:"name"`
	// Package is the directory and Go package under internal/generated. The
	// default is the name without the `quality_` prefix and without underscores.
	Package string `yaml:"package"`
	// Upsert is the full name of the request message that a write sends.
	Upsert string `yaml:"upsert"`
	// Read is the full name of the message that a read returns.
	Read string `yaml:"read"`

	// Exclude lists the fields that the schema does not show, on the upsert
	// side and on the read side.
	Exclude []string `yaml:"exclude"`
	// Computed lists the fields that only the provider or the server sets.
	Computed []string `yaml:"computed"`
	// UseStateForUnknown lists the computed fields that keep their value from
	// the state in a plan.
	UseStateForUnknown []string `yaml:"use_state_for_unknown"`
	// Required lists the fields that are required for the provider only.
	Required []string `yaml:"required"`
	// ForceReplace lists the fields whose change replaces the object.
	ForceReplace []string `yaml:"force_replace"`
	// OptionalComputed lists the fields that a person can change in the app.
	// If the configuration does not set one, the plan keeps the stored value.
	// A field that only the read message has can be in this list: the
	// generated ToProto does not set it, so the resource writes it.
	OptionalComputed []string `yaml:"optional_computed"`
	// KeepStoredBelow lists the objects whose API keeps a stored field that a
	// write omits. Each attribute below the path that the configuration can
	// set is then Optional and Computed, and keeps its value from the state in
	// a plan. These attributes are not changed: an attribute in a oneof, a
	// write-only attribute, and an attribute in an element of a list or a map.
	KeepStoredBelow []string `yaml:"keep_stored_below"`
	// WriteOnly lists the secret fields. Each field becomes a write-only,
	// sensitive attribute `<field>_wo` and a number `<field>_wo_version`. The
	// state keeps neither the secret nor a hash of it. A path must not go
	// through a list or a map, and no object above it can be Computed.
	WriteOnly []string `yaml:"write_only"`
	// Flatten lists the fields whose message has one field with the same name.
	// The attribute then has the type of that one field.
	Flatten []string `yaml:"flatten"`
	// ReadFrom maps a path to the field of the read message that gives its
	// value, for example `selection.query.resolver_ql: rendered_resolver_ql`.
	// That read field is then not an attribute.
	ReadFrom map[string]string `yaml:"read_from"`
	// CustomType maps a path to the name of a custom attribute type, for
	// example `selection.query.resolver_ql: resolverql`. See customTypes in
	// build.go for the names. The attribute must be a single string.
	CustomType map[string]string `yaml:"custom_type"`
	// Description maps a path to the text that replaces the proto field
	// comment as the attribute description. Use it only if the comment tells
	// the user something that is wrong for the provider. The generator still
	// adds the known enum values and the oneof rule.
	Description map[string]string `yaml:"description"`
}

// PackageName returns the Go package of the resource.
func (r ResourceConfig) PackageName() string {
	if r.Package != "" {
		return r.Package
	}
	return strings.ReplaceAll(strings.TrimPrefix(r.Name, "quality_"), "_", "")
}

// LoadConfig reads and parses a tfschema.yaml file.
func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseConfig(b)
}

// ParseConfig parses the content of a tfschema.yaml file. An unknown key is
// an error.
func ParseConfig(b []byte) (*Config, error) {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("tfschema.yaml: %w", err)
	}
	seen := map[string]bool{}
	for _, r := range cfg.Resources {
		if r.Name == "" || r.Upsert == "" || r.Read == "" {
			return nil, fmt.Errorf("tfschema.yaml: each resource needs name, upsert and read")
		}
		if seen[r.PackageName()] {
			return nil, fmt.Errorf("tfschema.yaml: two resources use the package %q", r.PackageName())
		}
		seen[r.PackageName()] = true
	}
	return &cfg, nil
}

// pathSet is a set of configured paths. It records which paths the generator
// used. A path that the generator never used does not exist in the protos.
type pathSet struct {
	key   string
	paths map[string]bool
}

func newPathSet(key string, paths []string) *pathSet {
	s := &pathSet{key: key, paths: map[string]bool{}}
	for _, p := range paths {
		s.paths[p] = false
	}
	return s
}

func (s *pathSet) has(p string) bool {
	_, ok := s.paths[p]
	if ok {
		s.paths[p] = true
	}
	return ok
}

func (s *pathSet) unused() []string {
	var out []string
	for p, used := range s.paths {
		if !used {
			out = append(out, s.key+": "+p)
		}
	}
	sort.Strings(out)
	return out
}
