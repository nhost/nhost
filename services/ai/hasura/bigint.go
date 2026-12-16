package hasura

import (
	"encoding/json"
	"fmt"
)

// BigInt accepts PostgreSQL bigint values with or without Hasura's
// stringify_numeric_types setting. Mutation and filter inputs stay numeric.
type BigInt int64

// UnmarshalJSON decodes integers without converting them through float64.
func (v *BigInt) UnmarshalJSON(data []byte) error {
	var number json.Number
	if err := json.Unmarshal(data, &number); err != nil {
		return fmt.Errorf("decode bigint: %w", err)
	}

	n, err := number.Int64()
	if err != nil {
		return fmt.Errorf("parse bigint: %w", err)
	}

	*v = BigInt(n)

	return nil
}
