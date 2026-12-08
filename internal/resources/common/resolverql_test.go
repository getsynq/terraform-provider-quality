package common

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// fakeTranslator removes the spaces and counts the calls.
func fakeTranslator(calls *int, fail map[string]bool) ResolverQLTranslator {
	return func(_ context.Context, text string) (string, error) {
		*calls++
		if fail[text] {
			return "", errors.New("translate failed")
		}
		if strings.HasPrefix(text, "legacy") {
			return "", nil
		}
		return strings.ReplaceAll(text, " ", ""), nil
	}
}

func TestResolverQLSemanticEquals(t *testing.T) {
	ctx := context.Background()
	calls := 0
	SetResolverQLTranslator(fakeTranslator(&calls, map[string]bool{"broken( )": true}))
	t.Cleanup(func() { SetResolverQLTranslator(nil) })

	cases := []struct {
		a, b ResolverQLValue
		want bool
	}{
		{NewResolverQLValue(`in_folder("a")`), NewResolverQLValue(`in_folder("a")`), true},
		{NewResolverQLValue(`in_folder( "a" )`), NewResolverQLValue(`in_folder("a")`), true},
		{NewResolverQLValue(`in_folder("a")`), NewResolverQLValue(`in_folder("b")`), false},
		{NewResolverQLValue(`broken( )`), NewResolverQLValue(`broken()`), false},
		{NewResolverQLValue(`legacy a`), NewResolverQLValue(`legacy  a`), false},
		{NewResolverQLNull(), NewResolverQLNull(), true},
		{NewResolverQLNull(), NewResolverQLValue(""), false},
	}
	for _, c := range cases {
		got, d := c.a.StringSemanticEquals(ctx, c.b)
		if d.HasError() {
			t.Fatalf("%v vs %v: %v", c.a, c.b, d)
		}
		if got != c.want {
			t.Errorf("%v vs %v = %v, want %v", c.a, c.b, got, c.want)
		}
	}

	before := calls
	NewResolverQLValue(`in_folder( "a" )`).StringSemanticEquals(ctx, NewResolverQLValue(`in_folder("a")`))
	if calls != before {
		t.Errorf("cached texts made %d calls", calls-before)
	}
}

func TestResolverQLWithoutTranslator(t *testing.T) {
	SetResolverQLTranslator(nil)
	ctx := context.Background()
	if eq, _ := NewResolverQLValue("a ").StringSemanticEquals(ctx, NewResolverQLValue("a")); eq {
		t.Error("without a translator, different texts are not equal")
	}
	if eq, _ := NewResolverQLValue("a").StringSemanticEquals(ctx, NewResolverQLValue("a")); !eq {
		t.Error("equal texts are equal")
	}
}

func TestResolverQLType(t *testing.T) {
	ctx := context.Background()
	v, err := ResolverQLType{}.ValueFromTerraform(ctx, tftypes.NewValue(tftypes.String, "x"))
	if err != nil {
		t.Fatal(err)
	}
	rv, ok := v.(ResolverQLValue)
	if !ok || rv.ValueString() != "x" {
		t.Fatalf("got %#v", v)
	}
	if !rv.Type(ctx).Equal(ResolverQLType{}) {
		t.Error("type mismatch")
	}
	if rv.Equal(NewResolverQLValue("y")) || !rv.Equal(NewResolverQLValue("x")) {
		t.Error("Equal is wrong")
	}
}
