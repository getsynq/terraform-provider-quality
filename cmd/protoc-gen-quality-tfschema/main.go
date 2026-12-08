// Command protoc-gen-quality-tfschema is a protoc plugin. It writes the
// schema, the model and the proto conversions of each resource in
// tfschema.yaml.
//
// Parameters:
//
//	config=<path>         the tfschema.yaml file, relative to the working directory
//	import_prefix=<path>  the Go import path of the output directory
package main

import (
	"flag"
	"fmt"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/pluginpb"
)

const defaultImportPrefix = "github.com/getsynq/terraform-provider-quality/internal/generated"

func main() {
	var flags flag.FlagSet
	config := flags.String("config", "tfschema.yaml", "the tfschema.yaml file")
	importPrefix := flags.String("import_prefix", defaultImportPrefix, "the Go import path of the output directory")
	protogen.Options{ParamFunc: flags.Set}.Run(func(gen *protogen.Plugin) error {
		cfg, err := LoadConfig(*config)
		if err != nil {
			return err
		}
		return Run(gen, cfg, *importPrefix)
	})
}

// Run writes one file for each resource of the config.
func Run(gen *protogen.Plugin, cfg *Config, importPrefix string) error {
	gen.SupportedFeatures = uint64(pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL)
	msgs := map[protoreflect.FullName]*protogen.Message{}
	var walk func([]*protogen.Message)
	walk = func(ms []*protogen.Message) {
		for _, m := range ms {
			msgs[m.Desc.FullName()] = m
			walk(m.Messages)
		}
	}
	for _, f := range gen.Files {
		walk(f.Messages)
	}
	for _, rc := range cfg.Resources {
		res, err := BuildResource(msgs, rc)
		if err != nil {
			return err
		}
		if err := Generate(gen, res, importPrefix); err != nil {
			return fmt.Errorf("%s: %w", rc.Name, err)
		}
	}
	return nil
}
