package metadata

import (
	"encoding/json/jsontext"
	"math"
	"strconv"
	"strings"
)

func convertSelectLimit(raw jsontext.Value) (*int, string) {
	kind := raw.Kind()

	switch kind {
	case jsontext.KindInvalid, jsontext.KindNull:
		return nil, ""
	case jsontext.KindNumber:
		if n, ok := exactDecimalInt(strings.TrimSpace(string(raw))); ok {
			return &n, ""
		}
	case jsontext.KindTrue, jsontext.KindFalse:
		return nil, "limit: expected an integer or null, got boolean"
	case jsontext.KindBeginObject:
		return nil, "limit: expected an integer or null, got object"
	case jsontext.KindBeginArray:
		return nil, "limit: expected an integer or null, got array"
	case jsontext.KindString, jsontext.KindEndArray, jsontext.KindEndObject:
		// Use the kind as reported by jsontext.
	}

	return nil, "limit: expected an integer or null, got " + kind.String()
}

// exactDecimalInt takes a JSON number token. It shifts the decimal point using
// digit counts so rounding, underflow, and oversized exponents cannot change
// the value accepted as a limit.
func exactDecimalInt(text string) (int, bool) {
	unsigned, negative := strings.CutPrefix(text, "-")
	mantissa, exponent := splitDecimalExponent(unsigned)
	whole, fraction, _ := strings.Cut(mantissa, ".")

	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return 0, true
	}

	exp, err := strconv.Atoi(exponent)
	if err != nil {
		return 0, false
	}

	significant := strings.TrimRight(digits, "0")
	minExp := len(fraction) - (len(digits) - len(significant))

	maxExp := minExp + (len(strconv.Itoa(math.MaxInt)) - len(significant))
	if exp < minExp || exp > maxExp {
		return 0, false
	}

	integer := significant + strings.Repeat("0", exp-minExp)
	if negative {
		integer = "-" + integer
	}

	n, err := strconv.Atoi(integer)

	return n, err == nil
}

func splitDecimalExponent(unsigned string) (string, string) {
	if i := strings.IndexAny(unsigned, "eE"); i >= 0 {
		return unsigned[:i], unsigned[i+1:]
	}

	return unsigned, "0"
}
