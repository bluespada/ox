package sessions

import (
	"bytes"
	"encoding/json"
)

// decodeJSON decodes JSON keeping numbers exact as json.Number.
func decodeJSON(data []byte, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	if decoder.More() {
		return contentError(msgTrailingJSON)
	}
	return nil
}

// JSONEquals reports whether two JSON values encode identically.
func JSONEquals(a, b any) bool {
	return JSONString(a) == JSONString(b)
}

// JSONString is the canonical JSON encoding of a value.
func JSONString(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return "<json error: " + err.Error() + ">"
	}
	return string(data)
}

// CloneJSON deep-copies a decoded JSON value.
func CloneJSON(value any) any {
	switch typed := value.(type) {
	case JSONObject:
		out := make(JSONObject, len(typed))
		for key, item := range typed {
			out[key] = CloneJSON(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = CloneJSON(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = CloneJSON(item)
		}
		return out
	default:
		return typed
	}
}

// CloneJSONObject deep-copies one JSON object.
func CloneJSONObject(value JSONObject) JSONObject {
	if value == nil {
		return nil
	}
	return CloneJSON(value).(JSONObject)
}

// IsJSONObject reports whether a decoded value is a JSON object.
func IsJSONObject(value any) bool {
	if value == nil {
		return false
	}
	_, ok := value.(map[string]any)
	return ok || isObject(value)
}

func isObject(value any) bool {
	switch value.(type) {
	case JSONObject:
		return true
	default:
		return false
	}
}
