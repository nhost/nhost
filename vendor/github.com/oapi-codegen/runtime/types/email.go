package types

import (
	"errors"
	"net/mail"

	"github.com/oapi-codegen/runtime/internal/jsoncodec"
)

// ErrValidationEmail is the sentinel error returned when an email fails validation
var ErrValidationEmail = errors.New("email: failed to pass regex validation")

// Email represents an email address.
// It is a string type that must pass regex validation before being marshalled
// to JSON or unmarshalled from JSON.
type Email string

func (e Email) MarshalJSON() ([]byte, error) {
	m, err := mail.ParseAddress(string(e))
	if err != nil {
		return nil, ErrValidationEmail
	}

	return jsoncodec.Marshal(m.Address)
}

func (e *Email) UnmarshalJSON(data []byte) error {
	if e == nil {
		return nil
	}

	var s string
	if err := jsoncodec.Unmarshal(data, &s); err != nil {
		return err
	}

	m, err := mail.ParseAddress(s)
	if err != nil {
		return ErrValidationEmail
	}

	// m.Address is the addr-spec with any quoting removed. For a quoted local
	// part such as "a b"@example.com that leaves a string that is no longer an
	// addr-spec: MarshalJSON, and any later parse, rejects it or reads a
	// different address. Accept only a value that survives its own round trip.
	if r, err := mail.ParseAddress(m.Address); err != nil || r.Address != m.Address {
		return ErrValidationEmail
	}

	*e = Email(m.Address)
	return nil
}
