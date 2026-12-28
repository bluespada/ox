package sessions

import (
	"encoding/json"
	"fmt"
	"sort"
)

// CheckpointInfo supplies replay state to a document checkpoint predicate.
type CheckpointInfo struct {
	DeltasSinceBase int
}

// DocDefinition describes one persisted JSON document kind.
type DocDefinition struct {
	Kind           string
	Version        int
	Scope          string // session, conversation or task
	Family         bool
	History        string // latest or rewindable (conversation only)
	Fork           string // asOf, current or initial (conversation only)
	Initial        func(seed any) (JSONObject, error)
	Migrate        func(value JSONObject, fromVersion int) (JSONObject, error)
	CheckpointWhen func(value JSONObject, ops []Op, info CheckpointInfo) bool
}

// DocAddress is the resolved logical address of one document handle.
type DocAddress struct {
	Scope DocumentScope
	Kind  string
	Key   string
}

// ValidateDefinition checks the static invariants of one definition.
func (d *DocDefinition) Validate() error {
	if d == nil {
		return newError(msgDocDefinitionNil)
	}
	if d.Kind == "" {
		return newError(msgDocKindRequired)
	}
	if d.Version < 1 {
		return newError(msgDocVersionPositive, d.Kind)
	}
	switch d.Scope {
	case "session", "task":
		if d.History != "" || d.Fork != "" {
			return newError(msgDocScopeNoHistory, d.Kind, d.Scope)
		}
	case "conversation":
		if d.History != "latest" && d.History != "rewindable" {
			return newError(msgDocConversationHistory, d.Kind)
		}
		switch d.Fork {
		case "asOf":
			if d.History != "rewindable" {
				return newError(msgDocAsOfFork, d.Kind)
			}
		case "current", "initial":
		default:
			return newError(msgDocConversationFork, d.Kind)
		}
	default:
		return newError(msgDocUnknownScope, d.Kind, d.Scope)
	}
	return nil
}

func (d *DocDefinition) Address(conversationID *ConversationID, taskID *TaskID, key string) (DocAddress, error) {
	if err := d.Validate(); err != nil {
		return DocAddress{}, err
	}
	if d.Family && key == "" {
		return DocAddress{}, newError(msgDocFamilyKey, d.Kind)
	}
	if !d.Family && key != "" {
		return DocAddress{}, newError(msgDocNotFamily, d.Kind)
	}
	address := DocAddress{Kind: d.Kind, Key: key}
	switch d.Scope {
	case "session":
		address.Scope = DocumentScope{Kind: "session"}
	case "conversation":
		if conversationID == nil {
			return DocAddress{}, newError(msgDocConversationID, d.Kind)
		}
		address.Scope = DocumentScope{Kind: "conversation", ConversationID: conversationID}
	case "task":
		if taskID == nil {
			return DocAddress{}, newError(msgDocTaskID, d.Kind)
		}
		address.Scope = DocumentScope{Kind: "task", TaskID: taskID}
	}
	return address, nil
}

func (a DocAddress) documentAddress() DocumentAddress {
	return DocumentAddress{Kind: a.Kind, Scope: a.Scope, Key: a.Key}
}

func (d *DocDefinition) create(id DocumentID, address DocAddress) DocumentCreate {
	create := DocumentCreate{ID: id, Kind: address.Kind, Scope: address.Scope, Key: address.Key}
	if d.Scope == "conversation" {
		create.History = d.History
		create.Fork = d.Fork
	}
	return create
}

func (d *DocDefinition) checkRecord(record *DocumentRecord) error {
	if record.Kind != d.Kind || record.Scope.Kind != d.Scope {
		return newError(msgDocMismatch, record.ID, record.Kind)
	}
	if d.Scope == "conversation" && (record.History != d.History || record.Fork != d.Fork) {
		return newError(msgDocMismatchSemantics, record.ID, record.Kind)
	}
	return nil
}

func (d *DocDefinition) materialize(stored *StoredDocument) (JSONObject, int, error) {
	if stored == nil {
		return nil, 0, nil
	}
	if err := d.checkRecord(&stored.Record); err != nil {
		return nil, 0, err
	}
	if stored.Version > d.Version {
		return nil, 0, newError(msgDocNewerVersion, stored.Record.ID, stored.Record.Kind, stored.Version, d.Version)
	}
	value := cloneJSONObject(stored.Value)
	if stored.Version < d.Version {
		if d.Migrate == nil {
			return nil, 0, newError(msgDocRequiresMigration, stored.Record.ID, stored.Record.Kind, stored.Version)
		}
		migrated, err := d.Migrate(value, stored.Version)
		if err != nil {
			return nil, 0, err
		}
		value = cloneJSONObject(migrated)
	}
	return value, stored.Version, nil
}

func canonicalJSON(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("<json error: %v>", err)
	}
	return string(data)
}

func jsonEqual(a, b any) bool {
	return canonicalJSON(a) == canonicalJSON(b)
}

// diffJSONOps produces simple set/delete deltas from an old to a new object.
func diffJSONOps(oldValue, newValue JSONObject) []Op {
	var ops []Op
	diffObjects(nil, oldValue, newValue, &ops)
	return ops
}

func diffObjects(path []any, oldValue, newValue map[string]any, ops *[]Op) {
	keys := map[string]bool{}
	for key := range oldValue {
		keys[key] = true
	}
	for key := range newValue {
		keys[key] = true
	}
	sorted := make([]string, 0, len(keys))
	for key := range keys {
		sorted = append(sorted, key)
	}
	sort.Strings(sorted)
	for _, key := range sorted {
		oldChild, oldOK := oldValue[key]
		newChild, newOK := newValue[key]
		childPath := appendPath(path, key)
		if !newOK {
			*ops = append(*ops, Op{"d", childPath})
			continue
		}
		if !oldOK {
			*ops = append(*ops, Op{"s", childPath, cloneJSON(newChild)})
			continue
		}
		if jsonEqual(oldChild, newChild) {
			continue
		}
		oldMap, oldIsMap := oldChild.(map[string]any)
		newMap, newIsMap := newChild.(map[string]any)
		oldObject, oldIsObject := oldChild.(JSONObject)
		newObject, newIsObject := newChild.(JSONObject)
		switch {
		case oldIsMap && newIsMap:
			diffObjects(childPath, oldMap, newMap, ops)
		case oldIsObject && newIsObject:
			diffObjects(childPath, map[string]any(oldObject), map[string]any(newObject), ops)
		case oldIsMap && newIsObject:
			diffObjects(childPath, oldMap, map[string]any(newObject), ops)
		case oldIsObject && newIsMap:
			diffObjects(childPath, map[string]any(oldObject), newMap, ops)
		default:
			*ops = append(*ops, Op{"s", childPath, cloneJSON(newChild)})
		}
	}
}

func appendPath(path []any, segment any) []any {
	out := make([]any, len(path)+1)
	copy(out, path)
	out[len(path)] = segment
	return out
}
