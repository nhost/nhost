package arguments_test

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/arguments"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/core"
)

const (
	fuzzAbsent  = -1 // userLimit / offset value meaning "argument not sent"
	fuzzMaxRows = 50
)

// FuzzCapLimit checks CapLimit against the modifiers arguments.ParseQuery can
// produce. Random fuzzer numbers are mapped onto realistic values: user
// limit/offset within GraphQL's 32-bit Int (negative means "not sent", since
// the parser rejects negatives), any non-negative permission cap (metadata
// does not bound it), and a table of 0–50 rows.
func FuzzCapLimit(f *testing.F) {
	seeds := []struct {
		hasOrder               bool
		userLimit, offset, cap int64
		rows                   uint8
		byPk                   bool
	}{
		{false, fuzzAbsent, fuzzAbsent, 0, 10, false}, // zero cap
		{true, 0, fuzzAbsent, 5, 10, false},           // user limit 0
		{true, 5, fuzzAbsent, 5, 10, false},           // user limit equals cap
		{true, 50, 3, 5, 10, false},                   // user limit above cap
		{true, fuzzAbsent, 20, 5, 10, false},          // offset past the end
		{false, 10, 0, 5, 0, false},                   // empty table
		{true, math.MaxInt32, math.MaxInt32, math.MaxInt32, 50, false},
		{false, fuzzAbsent, fuzzAbsent, math.MaxInt64, 50, false}, // largest cap
		{false, fuzzAbsent, fuzzAbsent, 0, 10, true},              // by_pk under a zero cap
		{false, fuzzAbsent, fuzzAbsent, 7, 10, true},              // by_pk under a cap
	}
	for _, s := range seeds {
		f.Add(s.hasOrder, s.userLimit, s.offset, s.cap, s.rows, s.byPk)
	}

	f.Fuzz(
		func(t *testing.T, hasOrder bool, userLimit, offset, capRaw int64, rowsRaw uint8, byPk bool) {
			limitCap := nonNegative(capRaw)
			rows := int(rowsRaw) % (fuzzMaxRows + 1)
			in := fuzzModifiers(hasOrder, toGraphQLInt(userLimit), toGraphQLInt(offset), byPk)
			before := limitValues(in)

			out := arguments.CapLimit(in, limitCap)

			assertWellFormed(t, out)
			assertLimitsCapped(t, out, limitCap)
			assertOthersPreserved(t, in, out)

			if got := limitValues(in); !slices.Equal(got, before) {
				t.Fatalf("input LIMIT values changed from %v to %v", before, got)
			}

			wantStart, wantCount := evalRows(in, rows)
			wantCount = min(wantCount, limitCap)

			gotStart, gotCount := evalRows(out, rows)
			if gotCount != wantCount || (wantCount > 0 && gotStart != wantStart) {
				t.Fatalf(
					"capped query returns %d rows from row %d, want the first %d of the uncapped "+
						"rows starting at row %d (cap %d, %d rows)",
					gotCount, gotStart, wantCount, wantStart, limitCap, rows,
				)
			}
		},
	)
}

// nonNegative maps any int64 onto 0..MaxInt64 without overflowing at MinInt64.
func nonNegative(v int64) int {
	if v < 0 {
		return int(-(v + 1))
	}

	return int(v)
}

// toGraphQLInt maps a fuzz value onto an argument the API can receive:
// fuzzAbsent for a negative value, otherwise a value within GraphQL's Int.
func toGraphQLInt(v int64) int {
	if v < 0 {
		return fuzzAbsent
	}

	return int(v % (math.MaxInt32 + 1))
}

// fuzzModifiers builds what ParseQuery emits (ORDER BY, LIMIT, OFFSET, each
// optional and in that order), or a by_pk selection's forced LIMIT 1.
func fuzzModifiers(hasOrder bool, userLimit, offset int, byPk bool) []arguments.QueryModifier {
	if byPk {
		return []arguments.QueryModifier{&arguments.Limit{Value: 1}}
	}

	var mods []arguments.QueryModifier

	if hasOrder {
		mods = append(mods, &arguments.OrderBy{
			Items: []arguments.OrderByItem{{Column: "id", Direction: core.OrderAsc}},
		})
	}

	if userLimit != fuzzAbsent {
		mods = append(mods, &arguments.Limit{Value: userLimit})
	}

	if offset != fuzzAbsent {
		mods = append(mods, &arguments.Offset{Value: offset})
	}

	return mods
}

// assertWellFormed requires the SQL order PostgreSQL and SQLite both accept:
// at most one ORDER BY, LIMIT and OFFSET each, in that order.
func assertWellFormed(t *testing.T, mods []arguments.QueryModifier) {
	t.Helper()

	const (
		orderRank = iota + 1
		limitRank
		offsetRank
	)

	last := 0

	for i, m := range mods {
		var rank int

		switch m.(type) {
		case *arguments.OrderBy:
			rank = orderRank
		case *arguments.Limit:
			rank = limitRank
		case *arguments.Offset:
			rank = offsetRank
		default:
			t.Fatalf("modifier %d has unexpected type %T", i, m)
		}

		if rank <= last {
			t.Fatalf("modifiers out of order or repeated: %s", describe(mods))
		}

		last = rank
	}
}

func assertLimitsCapped(t *testing.T, mods []arguments.QueryModifier, limitCap int) {
	t.Helper()

	values := limitValues(mods)
	if len(values) == 0 {
		t.Fatalf("no LIMIT after capping: %s", describe(mods))
	}

	for _, v := range values {
		if v < 0 || v > limitCap {
			t.Fatalf("LIMIT %d outside 0..%d: %s", v, limitCap, describe(mods))
		}
	}
}

// assertOthersPreserved requires ORDER BY and OFFSET to come back as the very
// same modifiers, in the same order.
func assertOthersPreserved(t *testing.T, in, out []arguments.QueryModifier) {
	t.Helper()

	nonLimits := func(mods []arguments.QueryModifier) []arguments.QueryModifier {
		var kept []arguments.QueryModifier

		for _, m := range mods {
			if _, ok := m.(*arguments.Limit); !ok {
				kept = append(kept, m)
			}
		}

		return kept
	}

	want, got := nonLimits(in), nonLimits(out)
	if len(want) != len(got) {
		t.Fatalf("ORDER BY/OFFSET changed: %s -> %s", describe(in), describe(out))
	}

	for i := range want {
		if want[i] != got[i] {
			t.Fatalf("ORDER BY/OFFSET changed: %s -> %s", describe(in), describe(out))
		}
	}
}

// evalRows returns which rows PostgreSQL returns for well-formed modifiers
// over a table of ids 1..rows: the first id and how many follow. It never
// adds offset and limit, so huge values cannot overflow.
func evalRows(mods []arguments.QueryModifier, rows int) (int, int) {
	offset, limit, hasLimit := 0, 0, false

	for _, m := range mods {
		switch mod := m.(type) {
		case *arguments.Limit:
			limit, hasLimit = mod.Value, true
		case *arguments.Offset:
			offset = mod.Value
		}
	}

	if offset >= rows {
		return offset + 1, 0
	}

	count := rows - offset
	if hasLimit && limit < count {
		count = limit
	}

	return offset + 1, count
}

func limitValues(mods []arguments.QueryModifier) []int {
	var values []int

	for _, m := range mods {
		if l, ok := m.(*arguments.Limit); ok {
			values = append(values, l.Value)
		}
	}

	return values
}

func describe(mods []arguments.QueryModifier) string {
	parts := make([]string, 0, len(mods))

	for _, m := range mods {
		switch mod := m.(type) {
		case *arguments.OrderBy:
			parts = append(parts, "ORDER BY")
		case *arguments.Limit:
			parts = append(parts, "LIMIT "+strconv.Itoa(mod.Value))
		case *arguments.Offset:
			parts = append(parts, "OFFSET "+strconv.Itoa(mod.Value))
		}
	}

	return "[" + strings.Join(parts, " ") + "]"
}
