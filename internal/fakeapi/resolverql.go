package fakeapi

import (
	"context"
	"errors"
	"strings"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/queries/v1/queriesv1grpc"
	queriesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/queries/v1"
)

type queriesSrv struct {
	queriesv1grpc.UnimplementedQueriesServiceServer
	s *Server
}

// TranslateResolverQl returns the canonical form of the expression, and an
// empty query. The fake does not compile ResolverQL.
func (q *queriesSrv) TranslateResolverQl(_ context.Context, req *queriesv1.TranslateResolverQlRequest) (*queriesv1.TranslateResolverQlResponse, error) {
	rendered, err := canonicalResolverQl(req.ResolverQl)
	if err != nil {
		return nil, invalid("resolver_ql: %v", err)
	}
	return &queriesv1.TranslateResolverQlResponse{Query: &queriesv1.Query{}, RenderedResolverQl: rendered}, nil
}

// CanonicalResolverQl returns the form of expr that the fake stores and
// returns as rendered_resolver_ql. Tests use it to make the expected value.
func CanonicalResolverQl(expr string) (string, error) { return canonicalResolverQl(expr) }

// canonicalResolverQl is a stand-in for the canonical rendering of the real
// server. It is not the real grammar. It changes the form of the text and
// keeps its meaning, so that tests of semantic equality see a difference:
//
//   - a string in single quotes gets double quotes;
//   - a run of white space outside a string becomes one space;
//   - no space after "(" and before ")" or ",", one space after ",";
//   - no space at the start and at the end.
//
// The function is idempotent. An empty expression, an open string or
// parentheses that do not match are an error, as INVALID_ARGUMENT.
func canonicalResolverQl(expr string) (string, error) {
	var b strings.Builder
	depth := 0
	space := false // a white space run is pending
	last := func() byte {
		s := b.String()
		if s == "" {
			return 0
		}
		return s[len(s)-1]
	}
	flushSpace := func(next byte) {
		if space && b.Len() > 0 && last() != '(' && next != ')' && next != ',' {
			b.WriteByte(' ')
		}
		space = false
	}
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			space = true
		case c == '"' || c == '\'':
			flushSpace(c)
			j := i + 1
			var lit strings.Builder
			for ; j < len(expr) && expr[j] != c; j++ {
				if expr[j] == '\\' && j+1 < len(expr) {
					lit.WriteByte(expr[j])
					j++
				}
				lit.WriteByte(expr[j])
			}
			if j >= len(expr) {
				return "", errors.New("a string has no end quote")
			}
			s := lit.String()
			if c == '\'' {
				s = strings.ReplaceAll(strings.ReplaceAll(s, `\'`, `'`), `"`, `\"`)
			}
			b.WriteString(`"` + s + `"`)
			i = j
		case c == ',':
			space = false
			b.WriteString(",")
			space = true
		default:
			flushSpace(c)
			if c == '(' {
				depth++
			}
			if c == ')' {
				depth--
				if depth < 0 {
					return "", errors.New(`a ")" has no "("`)
				}
			}
			b.WriteByte(c)
		}
	}
	if depth != 0 {
		return "", errors.New(`a "(" has no ")"`)
	}
	if b.Len() == 0 {
		return "", errors.New("the expression is empty")
	}
	return b.String(), nil
}
