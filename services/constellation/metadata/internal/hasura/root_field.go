package hasura

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
)

// RootField accepts both Hasura's string shorthand and {name, comment} form.
type RootField struct {
	Name    string         `json:"name,omitempty"    yaml:"name,omitempty"`
	Comment string         `json:"comment,omitempty" yaml:"comment,omitempty"`
	Unknown jsontext.Value `json:",embed"            yaml:"-"`
}

// UnmarshalJSON decodes a custom table root from database metadata.
func (r *RootField) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		*r = RootField{Name: name, Comment: "", Unknown: nil}
		return nil
	}

	type raw RootField

	if err := json.Unmarshal(data, (*raw)(r)); err != nil {
		return fmt.Errorf("decoding root field: %w", err)
	}

	return nil
}

// MarshalJSON retains the shorthand for unannotated names.
func (r RootField) MarshalJSON() ([]byte, error) {
	type raw RootField

	var v any = raw(r)
	if r.Comment == "" && len(r.Unknown) == 0 {
		v = r.Name
	}

	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encoding root field: %w", err)
	}

	return data, nil
}

// UnmarshalYAML decodes a custom table root from exported metadata.
func (r *RootField) UnmarshalYAML(unmarshal func(any) error) error {
	var name string
	if err := unmarshal(&name); err == nil {
		*r = RootField{Name: name, Comment: "", Unknown: nil}
		return nil
	}

	type raw RootField

	if err := unmarshal((*raw)(r)); err != nil {
		return fmt.Errorf("decoding root field: %w", err)
	}

	return nil
}
