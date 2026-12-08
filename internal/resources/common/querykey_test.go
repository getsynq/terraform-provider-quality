package common

import (
	"testing"

	queriesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/queries/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

// The compiled queries of two texts, as the server's TranslateResolverQl
// gives them. The server stores `with_type("table", filter=X)` of a data
// product and reads it back as `and(with_type("table"), X)`.
const (
	filterQuery = `{"parts":[{"withType":{"traits":["alias:table"]}},{"query":{"parts":[{"withDataPlatformType":{"types":["DATA_PLATFORM_TYPE_SNOWFLAKE"]}}],"operand":"QUERY_OPERAND_AND"}}],"operand":"QUERY_OPERAND_AND"}`
	andQuery    = `{"parts":[{"query":{"parts":[{"withType":{"traits":["alias:table"]}}],"operand":"QUERY_OPERAND_AND"}},{"query":{"parts":[{"withDataPlatformType":{"types":["DATA_PLATFORM_TYPE_SNOWFLAKE"]}}],"operand":"QUERY_OPERAND_AND"}}],"operand":"QUERY_OPERAND_AND"}`
	orderQuery  = `{"parts":[{"withDataPlatformType":{"types":["DATA_PLATFORM_TYPE_SNOWFLAKE"]}},{"withType":{"traits":["alias:table"]}}]}`
	orQuery     = `{"parts":[{"withType":{"traits":["alias:table"]}},{"withDataPlatformType":{"types":["DATA_PLATFORM_TYPE_SNOWFLAKE"]}}],"operand":"QUERY_OPERAND_OR"}`
	exceptA     = `{"parts":[{"withType":{"traits":["alias:table"]}},{"withDataPlatformType":{"types":["DATA_PLATFORM_TYPE_SNOWFLAKE"]}}],"operand":"QUERY_OPERAND_EXCEPT"}`
	exceptB     = `{"parts":[{"withDataPlatformType":{"types":["DATA_PLATFORM_TYPE_SNOWFLAKE"]}},{"withType":{"traits":["alias:table"]}}],"operand":"QUERY_OPERAND_EXCEPT"}`
)

func translation(t *testing.T, query, rendered string) *queriesv1.TranslateResolverQlResponse {
	t.Helper()
	q := &queriesv1.Query{}
	if err := protojson.Unmarshal([]byte(query), q); err != nil {
		t.Fatal(err)
	}
	return queriesv1.TranslateResolverQlResponse_builder{Query: q, RenderedResolverQl: rendered}.Build()
}

func TestResolverQLKey(t *testing.T) {
	cases := []struct {
		name string
		a, b *queriesv1.TranslateResolverQlResponse
		want bool
	}{
		{"filter and nested and", translation(t, filterQuery, "a"), translation(t, andQuery, "b"), true},
		{"order of and parts", translation(t, filterQuery, "a"), translation(t, orderQuery, "c"), true},
		{"and is not or", translation(t, filterQuery, "a"), translation(t, orQuery, "d"), false},
		{"order of except parts", translation(t, exceptA, "e"), translation(t, exceptB, "f"), false},
		{"no query, same text", translation(t, `{}`, "x"), translation(t, `{}`, "x"), true},
		{"no query, other text", translation(t, `{}`, "x"), translation(t, `{}`, "y"), false},
	}
	for _, tc := range cases {
		a, err := resolverQLKey(tc.a)
		if err != nil {
			t.Fatal(err)
		}
		b, err := resolverQLKey(tc.b)
		if err != nil {
			t.Fatal(err)
		}
		if got := a == b && a != ""; got != tc.want {
			t.Errorf("%s: equal = %v, want %v", tc.name, got, tc.want)
		}
	}
}
