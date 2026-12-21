package payload

import "encoding/json"

type TaskSignalPayload struct {
	Name    string          `json:"name"`
	Version int             `json:"version"`
	Key     string          `json:"key"`
	Value   json.RawMessage `json:"value"`
}
