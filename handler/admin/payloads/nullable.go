package payloads

import (
	"bytes"
	"encoding/json"
)

// NullableBool decodes a JSON `true` / `false` / `null` value while
// remembering whether the key was present at all, so handlers can
// distinguish the three update intents the frontend form sends:
//
//	absent         → leave the stored value untouched
//	null           → clear the override (store NULL / inherit global default)
//	true / false   → store the explicit per-row override
//
// Use a value field so explicit null reaches UnmarshalJSON. Used by sites.resinEnabled / useUtls
// (z.boolean().nullable() on the frontend).
type NullableBool struct {
	Value   bool
	Present bool
	Null    bool
}

// UnmarshalJSON implements json.Unmarshaler for the tri-state wire value.
func (n *NullableBool) UnmarshalJSON(data []byte) error {
	n.Present = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		n.Null = true
		return nil
	}
	var value bool
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	n.Value = value
	return nil
}

// SetIfPresent applies a supplied override, including an explicit null.
func (n NullableBool) SetIfPresent(fields map[string]any, key string) {
	if n.Present {
		if n.Null {
			fields[key] = nil
		} else {
			fields[key] = n.Value
		}
	}
}
