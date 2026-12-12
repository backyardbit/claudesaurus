package jsfmt

import (
	"bytes"
	"encoding/json"
	"math"
)

// The functions below read JSON as strictly as the zod schemas of the TypeScript do: a string
// must be a JSON string, a missing key is not null, and null is not a missing key.
// encoding/json alone is more lenient (null fits any field).

func kind(raw json.RawMessage) byte {
	raw = bytes.TrimLeft(raw, " \t\r\n")
	if len(raw) == 0 {
		return 0
	}
	return raw[0]
}

// IsNull reports whether raw is the JSON null.
func IsNull(raw json.RawMessage) bool { return kind(raw) == 'n' }

// AsString reads a JSON string.
func AsString(raw json.RawMessage) (string, bool) {
	var value string
	if kind(raw) != '"' || json.Unmarshal(raw, &value) != nil {
		return "", false
	}
	return value, true
}

// AsBool reads a JSON boolean.
func AsBool(raw json.RawMessage) (bool, bool) {
	var value bool
	if (kind(raw) != 't' && kind(raw) != 'f') || json.Unmarshal(raw, &value) != nil {
		return false, false
	}
	return value, true
}

// AsNumber reads a JSON number.
func AsNumber(raw json.RawMessage) (float64, bool) {
	var value float64
	if first := kind(raw); (first != '-' && (first < '0' || first > '9')) ||
		json.Unmarshal(raw, &value) != nil {
		return 0, false
	}
	return value, true
}

// AsInt reads a JSON number that zod's int() accepts: a whole number in the safe integer range.
func AsInt(raw json.RawMessage) (int64, bool) {
	value, ok := AsNumber(raw)
	if !ok || value != math.Trunc(value) || math.Abs(value) > 1<<53-1 {
		return 0, false
	}
	return int64(value), true
}

// AsArray reads a JSON array.
func AsArray(raw json.RawMessage) ([]json.RawMessage, bool) {
	value := []json.RawMessage{}
	if kind(raw) != '[' || json.Unmarshal(raw, &value) != nil {
		return nil, false
	}
	return value, true
}

// AsStrings reads a JSON array of strings.
func AsStrings(raw json.RawMessage) ([]string, bool) {
	items, ok := AsArray(raw)
	if !ok {
		return nil, false
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		value, ok := AsString(item)
		if !ok {
			return nil, false
		}
		values = append(values, value)
	}
	return values, true
}

// Object is a JSON object whose values are not read yet.
type Object map[string]json.RawMessage

// AsObject reads a JSON object.
func AsObject(raw json.RawMessage) (Object, bool) {
	var value Object
	if kind(raw) != '{' || json.Unmarshal(raw, &value) != nil {
		return nil, false
	}
	return value, true
}

// String reads a key that must hold a string.
func (o Object) String(key string) (string, bool) {
	return AsString(o[key])
}

// OptionalString reads a key that holds a string or is missing (nil).
func (o Object) OptionalString(key string) (*string, bool) {
	raw, present := o[key]
	if !present {
		return nil, true
	}
	value, ok := AsString(raw)
	return &value, ok
}

// NullableString reads a key that must be there and holds a string or null (nil).
func (o Object) NullableString(key string) (*string, bool) {
	raw, present := o[key]
	if !present {
		return nil, false
	}
	if IsNull(raw) {
		return nil, true
	}
	value, ok := AsString(raw)
	return &value, ok
}

// NullishString reads a key that holds a string, or is null or missing (nil).
func (o Object) NullishString(key string) (*string, bool) {
	raw, present := o[key]
	if !present || IsNull(raw) {
		return nil, true
	}
	value, ok := AsString(raw)
	return &value, ok
}

// Strings reads a key that must hold an array of strings.
func (o Object) Strings(key string) ([]string, bool) {
	return AsStrings(o[key])
}

// Bool reads a key that must hold a boolean.
func (o Object) Bool(key string) (bool, bool) {
	return AsBool(o[key])
}

// Object reads a key that must hold an object.
func (o Object) Object(key string) (Object, bool) {
	return AsObject(o[key])
}
