package api //nolint:revive,nolintlint

import (
	"fmt"
	"time"
)

const format = time.RFC1123

// Time wraps an HTTP header timestamp. The OpenAPI runtime formats types
// convertible to time.Time as RFC3339, bypassing their MarshalText method.
type Time struct {
	Value time.Time
}

func (dt Time) MarshalText() ([]byte, error) {
	return []byte(dt.String()), nil
}

func (dt *Time) UnmarshalText(text []byte) error {
	if len(text) == 0 || string(text) == `""` {
		*dt = Time{Value: time.Time{}}
		return nil
	}

	t, err := time.Parse(format, string(text))
	if err != nil {
		return fmt.Errorf("parsing HTTP date: %w", err)
	}

	dt.Value = t

	return nil
}

func (dt Time) String() string {
	if dt.Value.IsZero() {
		return ""
	}

	return dt.Value.Format(format)
}

func Date(year int, month time.Month, day, hour, minute, sec, nsec int, loc *time.Location) Time {
	return Time{Value: time.Date(year, month, day, hour, minute, sec, nsec, loc)}
}
