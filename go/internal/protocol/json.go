// Package protocol holds the messages that pass between the main process and the page, and the
// ACP objects they carry. It ports src/shared/protocol.ts, meta.ts and subagents.ts.
//
// The JSON these types encode to matches what the TypeScript side writes with JSON.stringify: the
// same field names, in the same order, with the same fields left out. Encode with Marshal (or
// EncodeMainMessage and EncodeUiMessage), not with encoding/json's Marshal, which escapes <, > and
// & and so writes different bytes for the same message.
package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// Marshal encodes a value the way JSON.stringify does: no HTML escaping, and U+2028 and U+2029
// written as they are.
func Marshal(v any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		return nil, err
	}
	return unescapeSeparators(bytes.TrimSuffix(buffer.Bytes(), []byte("\n"))), nil
}

// MarshalIndent is JSON.stringify(v, null, 2).
func MarshalIndent(v any) ([]byte, error) {
	compact, err := Marshal(v)
	if err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	if err := json.Indent(&buffer, compact, "", "  "); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// unescapeSeparators undoes the one escape encoding/json always writes and JSON.stringify never
// does:   and   inside strings.
func unescapeSeparators(data []byte) []byte {
	if !bytes.Contains(data, []byte(`\u202`)) {
		return data
	}
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' || i+1 >= len(data) {
			out = append(out, data[i])
			continue
		}
		if data[i+1] == 'u' && i+5 < len(data) {
			switch string(data[i+2 : i+6]) {
			case "2028":
				out = append(out, " "...)
				i += 5
				continue
			case "2029":
				out = append(out, " "...)
				i += 5
				continue
			}
		}
		out = append(out, data[i], data[i+1])
		i++
	}
	return out
}

// tagged encodes a message's fields with its "type" first.
func tagged(kind string, fields any) ([]byte, error) {
	body, err := Marshal(fields)
	if err != nil {
		return nil, err
	}
	head, err := Marshal(kind)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(body)+len(head)+10)
	out = append(out, `{"type":`...)
	out = append(out, head...)
	if len(body) > 2 {
		out = append(out, ',')
		out = append(out, body[1:]...)
	} else {
		out = append(out, '}')
	}
	return out, nil
}

// Member is one key of an Object.
type Member struct {
	Key   string
	Value any
}

// Object is a JSON object whose keys keep the order they were added in, as a JavaScript object's
// do. Go maps encode with sorted keys, so anything whose key order shows must be an Object.
type Object []Member

// MarshalJSON writes the members in order.
func (o Object) MarshalJSON() ([]byte, error) {
	var buffer bytes.Buffer
	buffer.WriteByte('{')
	for i, member := range o {
		if i > 0 {
			buffer.WriteByte(',')
		}
		key, err := Marshal(member.Key)
		if err != nil {
			return nil, err
		}
		value, err := Marshal(member.Value)
		if err != nil {
			return nil, err
		}
		buffer.Write(key)
		buffer.WriteByte(':')
		buffer.Write(value)
	}
	buffer.WriteByte('}')
	return buffer.Bytes(), nil
}

// RawMember is one key of a decoded JSON object, with its value's bytes.
type RawMember struct {
	Key   string
	Value json.RawMessage
}

// ObjectMembers reads a JSON object's keys and values in the order they are written. It reports
// false for anything that is not an object. A key written twice appears once, at its first
// position, with its last value, as JSON.parse would have it.
func ObjectMembers(data []byte) ([]RawMember, bool) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, false
	}
	members := []RawMember{}
	index := map[string]int{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, false
		}
		key, ok := token.(string)
		if !ok {
			return nil, false
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, false
		}
		if at, seen := index[key]; seen {
			members[at].Value = value
			continue
		}
		index[key] = len(members)
		members = append(members, RawMember{Key: key, Value: value})
	}
	if _, err := decoder.Token(); err != nil {
		return nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}
	return members, true
}

// Field returns the value of one key of a JSON object, or nil when the data is not an object or
// has no such key.
func Field(data []byte, key string) json.RawMessage {
	members, ok := ObjectMembers(data)
	if !ok {
		return nil
	}
	for _, member := range members {
		if member.Key == key {
			return member.Value
		}
	}
	return nil
}

// IsNull reports whether a value is missing or JSON null: what TypeScript's ?? treats as absent.
func IsNull(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) == 0 || string(trimmed) == "null"
}

// AsString reads a JSON string, and reports false for any other value.
func AsString(data []byte) (string, bool) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", false
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err != nil {
		return "", false
	}
	return text, true
}

// AsNumber reads a JSON number, and reports false for any other value.
func AsNumber(data []byte) (float64, bool) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || !(trimmed[0] == '-' || (trimmed[0] >= '0' && trimmed[0] <= '9')) {
		return 0, false
	}
	var number float64
	if err := json.Unmarshal(trimmed, &number); err != nil {
		return 0, false
	}
	return number, true
}

// OptionalString reads a JSON string, and is nil for any other value: a field that zod reads
// with z.string().optional().catch(undefined).
func OptionalString(data []byte) *string {
	text, ok := AsString(data)
	if !ok {
		return nil
	}
	return &text
}

// OptionalNumber reads a JSON number, and is nil for any other value.
func OptionalNumber(data []byte) *float64 {
	number, ok := AsNumber(data)
	if !ok {
		return nil
	}
	return &number
}

// IsObject reports whether a value is a JSON object.
func IsObject(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}

// AsArray reads the items of a JSON array, and reports false for any other value.
func AsArray(data []byte) ([]json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, false
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, false
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	return items, true
}

func clone(data []byte) json.RawMessage {
	if data == nil {
		return nil
	}
	return append(json.RawMessage(nil), data...)
}

func typeOf(data []byte) (string, error) {
	kind, ok := AsString(Field(data, "type"))
	if !ok {
		return "", fmt.Errorf("protocol: message has no type")
	}
	return kind, nil
}

// AsBool reads a JSON boolean, and reports false for any other value.
func AsBool(data []byte) (value bool, ok bool) {
	switch string(bytes.TrimSpace(data)) {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}
