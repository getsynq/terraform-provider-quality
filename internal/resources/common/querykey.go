package common

import (
	"bytes"
	"slices"

	queriesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/queries/v1"
	"google.golang.org/protobuf/proto"
)

// resolverQLKey returns the key that the semantic equality compares for one
// translation. Two texts select the same assets if their keys are equal.
//
// The key is the compiled query in a normal form, because the server can read
// a query back in another text that has another canonical form, for example
// with_type("table", filter=X) as and(with_type("table"), X). If the
// response has no compiled query, the key is the canonical text. If it has
// neither, the key is "".
func resolverQLKey(resp *queriesv1.TranslateResolverQlResponse) (string, error) {
	if q := resp.GetQuery(); len(q.GetParts()) > 0 {
		n := normalQuery(q)
		// A query with one nested query part is that nested query.
		for len(n.GetParts()) == 1 && n.GetParts()[0].GetQuery() != nil {
			n = n.GetParts()[0].GetQuery()
		}
		b, err := proto.MarshalOptions{Deterministic: true}.Marshal(n)
		if err != nil {
			return "", err
		}
		return "query:" + string(b), nil
	}
	if r := resp.GetRenderedResolverQl(); r != "" {
		return "text:" + r, nil
	}
	return "", nil
}

// commutative tells if the order of the parts does not change the result.
func commutative(op queriesv1.QueryOperand) bool {
	return op == queriesv1.QueryOperand_QUERY_OPERAND_UNSPECIFIED ||
		op == queriesv1.QueryOperand_QUERY_OPERAND_AND ||
		op == queriesv1.QueryOperand_QUERY_OPERAND_OR
}

// operand returns op, with AND for the unspecified operand.
func operand(op queriesv1.QueryOperand) queriesv1.QueryOperand {
	if op == queriesv1.QueryOperand_QUERY_OPERAND_UNSPECIFIED {
		return queriesv1.QueryOperand_QUERY_OPERAND_AND
	}
	return op
}

// normalQuery returns a copy of q in a normal form, with the same result:
//
//   - the unspecified operand is AND;
//   - a nested AND or OR query with one part is that part;
//   - an AND or OR part of a query with the same operand gives its parts to
//     that query;
//   - the parts of an AND or OR query are in a fixed order.
//
// The parts of the other operands keep their order, as EXCEPT, UPSTREAM and
// DOWNSTREAM read them by position.
func normalQuery(q *queriesv1.Query) *queriesv1.Query {
	op := operand(q.GetOperand())
	var parts []*queriesv1.Query_QueryPart
	for _, p := range q.GetParts() {
		p = normalPart(p)
		if sub := p.GetQuery(); sub != nil && commutative(op) && operand(sub.GetOperand()) == op {
			parts = append(parts, sub.GetParts()...)
			continue
		}
		parts = append(parts, p)
	}
	if commutative(op) {
		keys := make(map[*queriesv1.Query_QueryPart][]byte, len(parts))
		for _, p := range parts {
			keys[p], _ = proto.MarshalOptions{Deterministic: true}.Marshal(p)
		}
		slices.SortStableFunc(parts, func(a, b *queriesv1.Query_QueryPart) int { return bytes.Compare(keys[a], keys[b]) })
	}
	return queriesv1.Query_builder{Parts: parts, Operand: op}.Build()
}

// normalPart returns p in a normal form. A nested AND or OR query with one
// part is that part.
func normalPart(p *queriesv1.Query_QueryPart) *queriesv1.Query_QueryPart {
	sub := p.GetQuery()
	if sub == nil {
		return p
	}
	n := normalQuery(sub)
	if len(n.GetParts()) == 1 && commutative(n.GetOperand()) {
		return n.GetParts()[0]
	}
	return queriesv1.Query_QueryPart_builder{Query: n}.Build()
}
