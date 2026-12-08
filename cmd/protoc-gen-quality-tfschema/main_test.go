package main

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

var update = flag.Bool("update", false, "rewrite the golden files")

const goldenPrefix = "github.com/getsynq/terraform-provider-quality/cmd/protoc-gen-quality-tfschema/testdata/golden"

// generate runs the generator on the test image with the config.
func generate(t *testing.T, config []byte) (map[string]string, error) {
	t.Helper()
	b, err := os.ReadFile("testdata/image.binpb")
	if err != nil {
		t.Fatal(err)
	}
	var fds descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(b, &fds); err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseConfig(config)
	if err != nil {
		return nil, err
	}
	gen, err := protogen.Options{}.New(&pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"quality/test/v1/widget.proto"},
		ProtoFile:      fds.GetFile(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := Run(gen, cfg, goldenPrefix); err != nil {
		return nil, err
	}
	resp := gen.Response()
	if resp.GetError() != "" {
		t.Fatal(resp.GetError())
	}
	out := map[string]string{}
	for _, f := range resp.GetFile() {
		out[f.GetName()] = f.GetContent()
	}
	return out, nil
}

func testConfig(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/tfschema.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestGolden(t *testing.T) {
	files, err := generate(t, testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("the generator wrote no file")
	}
	for name, content := range files {
		golden := filepath.Join("testdata", "golden", name)
		if *update {
			if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(golden, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Fatalf("%s: %v (run go test -update)", name, err)
		}
		if !bytes.Equal(want, []byte(content)) {
			t.Errorf("%s differs from the golden file; run go test -update and review the diff", name)
		}
	}
}

func TestErrors(t *testing.T) {
	base := string(testConfig(t))
	tests := []struct {
		name    string
		edit    func(string) string
		wantErr string
	}{
		{
			name:    "cycle",
			edit:    func(s string) string { return strings.Replace(s, "      - kitchen.cycle.next\n", "", 1) },
			wantErr: "kitchen.cycle.next: the message quality.test.v1.Cycle contains itself",
		},
		{
			name:    "type that cannot be mapped",
			edit:    func(s string) string { return strings.Replace(s, "      - kitchen.unmappable\n", "", 1) },
			wantErr: "kitchen.unmappable: the generator cannot map the type google.protobuf.Any",
		},
		{
			name: "path that does not exist",
			edit: func(s string) string {
				return strings.Replace(s, "      - validate_only\n", "      - validate_only\n      - kitchen.nothing\n", 1)
			},
			wantErr: "these paths do not exist: exclude: kitchen.nothing",
		},
		{
			name:    "upsert and read types differ",
			edit:    func(s string) string { return strings.Replace(s, "    flatten:\n      - tags\n", "", 1) },
			wantErr: "tags: the upsert type",
		},
		{
			name: "flatten of a field that is not a wrapper",
			edit: func(s string) string {
				return strings.Replace(s, "      - tags\n", "      - tags\n      - kitchen.text\n", 1)
			},
			wantErr: "flatten: kitchen.text: the field is not a message with one field of the same name",
		},
		{
			name: "upsert message that does not exist",
			edit: func(s string) string {
				return strings.Replace(s, "quality.test.v1.WidgetRequest", "quality.test.v1.Nothing", 1)
			},
			wantErr: "upsert message quality.test.v1.Nothing does not exist",
		},
		{
			name:    "unknown custom type",
			edit:    func(s string) string { return strings.Replace(s, "query: resolverql", "query: nothing", 1) },
			wantErr: `custom_type: query: the generator does not know the custom type "nothing"`,
		},
		{
			name:    "custom type of an attribute that is not a string",
			edit:    func(s string) string { return strings.Replace(s, "query: resolverql", "tags: resolverql", 1) },
			wantErr: "custom_type: tags: the attribute is not a single string",
		},
		{
			name:    "custom type of a path that does not exist",
			edit:    func(s string) string { return strings.Replace(s, "query: resolverql", "nothing: resolverql", 1) },
			wantErr: "these paths do not exist: custom_type: nothing",
		},
		{
			name: "description of a path that does not exist",
			edit: func(s string) string {
				return strings.Replace(s, "      parent_id: ", "      nothing: ", 1)
			},
			wantErr: "these paths do not exist: description: nothing",
		},
		{
			name: "empty description",
			edit: func(s string) string {
				return strings.Replace(s, "      parent_id: The id of the parent widget. Get it from the `id` of another widget.", "      parent_id: \"\"", 1)
			},
			wantErr: "description: parent_id: the text is empty",
		},
		{
			name: "write-only field in a list",
			edit: func(s string) string {
				return strings.Replace(s, "    write_only:\n", "    write_only:\n      - kitchen.parts.name\n", 1)
			},
			wantErr: "write_only: kitchen.parts.name: the field is in a list or a map",
		},
		{
			name: "write-only field under a computed object",
			edit: func(s string) string {
				return strings.Replace(s, "    computed:\n", "    computed:\n      - kitchen.settings\n", 1)
			},
			wantErr: "write_only: kitchen.settings.password: the attribute kitchen.settings above it is Computed",
		},
		{
			name: "computed write-only field",
			edit: func(s string) string {
				return strings.Replace(s, "    computed:\n", "    computed:\n      - kitchen.api_key\n", 1)
			},
			wantErr: "write_only: kitchen.api_key: a write-only attribute cannot be computed",
		},
		{
			name: "keep_stored_below of a path that does not exist",
			edit: func(s string) string {
				return strings.Replace(s, "      - kitchen.settings\n    write_only", "      - kitchen.nothing\n    write_only", 1)
			},
			wantErr: "these paths do not exist: keep_stored_below: kitchen.nothing",
		},
		{
			name:    "unknown key",
			edit:    func(s string) string { return s + "    unknown_key: []\n" },
			wantErr: "field unknown_key not found",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := generate(t, []byte(tt.edit(base)))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestPackageAlias(t *testing.T) {
	for in, want := range map[string]string{
		"buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/owners/v1": "ownersv1",
		"github.com/hashicorp/terraform-plugin-framework/types":          "types",
		"google.golang.org/protobuf/types/known/timestamppb":             "timestamppb",
		"example.com/foo/v2beta1":                                        "foov2beta1",
	} {
		if got := packageAlias(in); got != want {
			t.Errorf("packageAlias(%q) = %q, want %q", in, got, want)
		}
	}
}
