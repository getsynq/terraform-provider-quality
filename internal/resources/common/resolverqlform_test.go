package common

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
)

func TestWarnResolverQLForm(t *testing.T) {
	ctx := context.Background()
	calls := 0
	SetResolverQLTranslator(fakeTranslator(&calls, nil))
	t.Cleanup(func() { SetResolverQLTranslator(nil) })

	p0 := path.Root("definition").AtName("parts").AtListIndex(0).AtName("resolver_ql")
	p1 := path.Root("definition").AtName("parts").AtListIndex(1).AtName("resolver_ql")

	cases := []struct {
		name         string
		plan, state  []Selection
		wantWarnings []string // the stored text in each warning, in order
	}{
		{
			name:  "same text",
			plan:  []Selection{{Path: p0, Text: `in_folder("a")`}},
			state: []Selection{{Path: p0, Text: `in_folder("a")`}},
		},
		{
			name:         "other form of the same query",
			plan:         []Selection{{Path: p0, Text: `in_folder( "a" )`}},
			state:        []Selection{{Path: p0, Text: `in_folder("a")`}},
			wantWarnings: []string{`in_folder("a")`},
		},
		{
			name:  "other query",
			plan:  []Selection{{Path: p0, Text: `in_folder("b")`}},
			state: []Selection{{Path: p0, Text: `in_folder("a")`}},
		},
		{
			name: "other order and other form",
			plan: []Selection{{Path: p0, Text: `with_type( "table" )`}, {Path: p1, Text: `in_folder("a")`}},
			state: []Selection{
				{Path: p0, Text: `in_folder("a")`},
				{Path: p1, Text: `with_type("table")`},
			},
			wantWarnings: []string{`with_type("table")`},
		},
		{
			name:  "no state",
			plan:  []Selection{{Path: p0, Text: `in_folder( "a" )`}},
			state: nil,
		},
		{
			name:  "unknown text",
			plan:  []Selection{{Path: p0, Text: ""}},
			state: []Selection{{Path: p0, Text: `in_folder("a")`}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			diags := WarnResolverQLForm(ctx, c.plan, c.state)
			if diags.HasError() {
				t.Fatalf("errors: %v", diags)
			}
			if len(diags) != len(c.wantWarnings) {
				t.Fatalf("got %d warnings, want %d: %v", len(diags), len(c.wantWarnings), diags)
			}
			for i, w := range c.wantWarnings {
				if !strings.Contains(diags[i].Detail(), w) {
					t.Errorf("warning %d does not give the stored text %s: %s", i, w, diags[i].Detail())
				}
			}
		})
	}
}

func TestWarnResolverQLFormWithoutTranslator(t *testing.T) {
	SetResolverQLTranslator(nil)
	p := path.Root("resolver_ql")
	diags := WarnResolverQLForm(context.Background(),
		[]Selection{{Path: p, Text: `in_folder( "a" )`}}, []Selection{{Path: p, Text: `in_folder("a")`}})
	if len(diags) != 0 {
		t.Fatalf("without a translator, no warning: %v", diags)
	}
}
