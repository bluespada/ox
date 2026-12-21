package sessions

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"

	"github.com/bluespada/ox/internal/schema/transport"
)

// decodeJSON decodes JSON keeping numbers exact as json.Number.
func decodeJSON(data []byte, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	if decoder.More() {
		return newError(msgTrailingJSON)
	}
	return nil
}

// decodeJSONValue decodes one JSON value with exact numbers.
func decodeJSONValue(data []byte) (any, error) {
	var value any
	if err := decodeJSON(data, &value); err != nil {
		return nil, err
	}
	return value, nil
}

// decodeJSONObject decodes one JSON object.
func decodeJSONObject(data []byte) (JSONObject, error) {
	var object JSONObject
	if err := decodeJSON(data, &object); err != nil {
		return nil, err
	}
	if object == nil {
		return nil, newError(msgJSONNotObject)
	}
	return object, nil
}

// cloneJSON deep-copies a decoded JSON value.
func cloneJSON(value any) any {
	switch typed := value.(type) {
	case JSONObject:
		out := make(JSONObject, len(typed))
		for key, item := range typed {
			out[key] = cloneJSON(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = cloneJSON(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneJSON(item)
		}
		return out
	default:
		return typed
	}
}

// cloneJSONObject deep-copies one JSON object.
func cloneJSONObject(value JSONObject) JSONObject {
	if value == nil {
		return nil
	}
	return cloneJSON(value).(JSONObject)
}

// cloneRaw copies a raw JSON value.
func cloneRaw(raw json.RawMessage) json.RawMessage {
	if raw == nil {
		return nil
	}
	return append(json.RawMessage(nil), raw...)
}

// cloneEntry copies an entry record and all its referenced data.
func cloneEntry(entry EntryRecord) EntryRecord {
	out := entry
	out.Model = cloneMessages(entry.Model)
	out.Data = cloneRaw(entry.Data)
	out.Head = cloneEntryID(entry.Head)
	out.ByTaskID = cloneTaskID(entry.ByTaskID)
	if entry.Edits != nil {
		out.Edits = make([]ContextEdit, len(entry.Edits))
		for i, edit := range entry.Edits {
			out.Edits[i] = ContextEdit{Target: edit.Target, Action: edit.Action, Messages: cloneMessages(edit.Messages)}
		}
	}
	return out
}

func cloneMessages(messages []transport.Message) []transport.Message {
	if messages == nil {
		return nil
	}
	out := make([]transport.Message, len(messages))
	copy(out, messages)
	for i := range out {
		if out[i].ToolCalls != nil {
			out[i].ToolCalls = append(out[i].ToolCalls[:0:0], out[i].ToolCalls...)
			for j := range out[i].ToolCalls {
				if out[i].ToolCalls[j].Arguments != nil {
					out[i].ToolCalls[j].Arguments = cloneRaw(out[i].ToolCalls[j].Arguments)
				}
			}
		}
	}
	return out
}

func cloneEntryID(id *EntryID) *EntryID {
	if id == nil {
		return nil
	}
	value := *id
	return &value
}

func cloneTaskID(id *TaskID) *TaskID {
	if id == nil {
		return nil
	}
	value := *id
	return &value
}

func cloneConversation(record ConversationRecord) ConversationRecord {
	out := record
	if record.Parent != nil {
		parent := *record.Parent
		out.Parent = &parent
	}
	if record.Owner != nil {
		owner := *record.Owner
		out.Owner = &owner
	}
	return out
}

func cloneTask(record TaskRecord) TaskRecord {
	out := record
	out.Trace = cloneRaw(record.Trace)
	out.Input = cloneRaw(record.Input)
	out.State.Checkpoint = cloneRaw(record.State.Checkpoint)
	out.State.Wake = cloneRaw(record.State.Wake)
	out.State.Outcome = cloneRaw(record.State.Outcome)
	out.State.Policy = cloneRaw(record.State.Policy)
	out.State.Signals = cloneRaw(record.State.Signals)
	if record.State.On != nil {
		out.State.On = append([]TaskID(nil), record.State.On...)
	}
	if record.Links != nil {
		out.Links = make([]json.RawMessage, len(record.Links))
		for i := range record.Links {
			out.Links[i] = cloneRaw(record.Links[i])
		}
	}
	if record.Memos != nil {
		out.Memos = make(map[string]json.RawMessage, len(record.Memos))
		for key, value := range record.Memos {
			out.Memos[key] = cloneRaw(value)
		}
	}
	if record.Owner != nil {
		owner := *record.Owner
		out.Owner = &owner
	}
	if record.StartedAt != nil {
		value := *record.StartedAt
		out.StartedAt = &value
	}
	if record.EndedAt != nil {
		value := *record.EndedAt
		out.EndedAt = &value
	}
	if record.Restarts != nil {
		value := *record.Restarts
		out.Restarts = &value
	}
	return out
}

func cloneSubmission(record SubmissionRecord) SubmissionRecord {
	out := record
	out.Trace = cloneRaw(record.Trace)
	out.Detail = cloneRaw(record.Detail)
	if record.Notify != nil {
		notify := *record.Notify
		out.Notify = &notify
	}
	if record.Entry != nil {
		entry := *record.Entry
		out.Entry = &entry
	}
	if record.Answer != nil {
		answer := *record.Answer
		out.Answer = &answer
	}
	return out
}

func cloneDocumentContent(content DocumentContent) DocumentContent {
	out := content
	out.Value = cloneJSONObject(content.Value)
	if content.Ops != nil {
		out.Ops = make([]Op, len(content.Ops))
		for i := range content.Ops {
			out.Ops[i] = Op(cloneJSON([]any(content.Ops[i])).([]any))
		}
	}
	return out
}

func cloneDocumentRecord(record DocumentRecord) DocumentRecord {
	out := record
	if record.RetiredAt != nil {
		value := *record.RetiredAt
		out.RetiredAt = &value
	}
	return out
}

func cloneDocumentCreate(record DocumentCreate) DocumentCreate {
	return record
}

func cloneStorageWrite(write StorageWrite) StorageWrite {
	out := write
	switch write.Type {
	case WriteConversation:
		if write.Conversation != nil {
			value := cloneConversation(*write.Conversation)
			out.Conversation = &value
		}
	case WriteEntry:
		if write.Entry != nil {
			value := cloneEntry(*write.Entry)
			out.Entry = &value
		}
	case WriteTask:
		if write.Task != nil {
			value := cloneTask(*write.Task)
			out.Task = &value
		}
	case WriteSubmission:
		if write.Submission != nil {
			value := cloneSubmission(*write.Submission)
			out.Submission = &value
		}
	case WriteDocumentCreate, WriteDocumentCopy:
		if write.Record != nil {
			value := cloneDocumentCreate(*write.Record)
			out.Record = &value
		}
		if write.Source != nil {
			value := *write.Source
			out.Source = &value
		}
		if write.Content != nil {
			value := cloneDocumentContent(*write.Content)
			out.Content = &value
		}
	case WriteDocumentChange:
		if write.Content != nil {
			value := cloneDocumentContent(*write.Content)
			out.Content = &value
		}
	}
	return out
}

func cloneOp(op Op) Op {
	return Op(cloneJSON([]any(op)).([]any))
}

func cloneOps(ops []Op) []Op {
	if ops == nil {
		return nil
	}
	out := make([]Op, len(ops))
	for i := range ops {
		out[i] = cloneOp(ops[i])
	}
	return out
}

// pathSegment converts one delta path segment to a map key or slice index.
func pathSegment(segment any) (key string, index int, isIndex bool, err error) {
	switch value := segment.(type) {
	case string:
		return value, 0, false, nil
	case json.Number:
		i, err := strconv.Atoi(value.String())
		if err != nil {
			return "", 0, false, newError(msgInvalidPathIndexQ, value)
		}
		return "", i, true, nil
	case float64:
		if value != math.Trunc(value) {
			return "", 0, false, newError(msgInvalidPathIndexV, value)
		}
		return "", int(value), true, nil
	case int:
		return "", value, true, nil
	case int64:
		return "", int(value), true, nil
	default:
		return "", 0, false, newError(msgInvalidPathSegment, segment)
	}
}

func asPath(value any) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, newError(msgDeltaPathNotArray)
	}
	return array, nil
}

func asString(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", newError(msgDeltaStringArgument)
	}
	return text, nil
}

func asInt(value any) (int, error) {
	switch number := value.(type) {
	case json.Number:
		i, err := strconv.Atoi(number.String())
		if err != nil {
			return 0, newError(msgDeltaIntegerInvalidCause, err)
		}
		return i, nil
	case float64:
		if number != math.Trunc(number) {
			return 0, newError(msgDeltaIntegerNotInteger)
		}
		return int(number), nil
	case int:
		return number, nil
	case int64:
		return int(number), nil
	default:
		return 0, newError(msgDeltaIntegerInvalid)
	}
}

func asJSONArray(value any) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, newError(msgDeltaArrayArgument)
	}
	return array, nil
}

func containerChild(container any, segment any) (any, error) {
	key, index, isIndex, err := pathSegment(segment)
	if err != nil {
		return nil, err
	}
	switch typed := container.(type) {
	case JSONObject:
		if isIndex {
			key = strconv.Itoa(index)
		}
		return typed[key], nil
	case map[string]any:
		if isIndex {
			key = strconv.Itoa(index)
		}
		return typed[key], nil
	case []any:
		if !isIndex || index < 0 || index >= len(typed) {
			return nil, newError(msgDeltaPathIndexRange, index)
		}
		return typed[index], nil
	default:
		return nil, newError(msgDeltaPathNonContainer)
	}
}

func applyPath(root any, path []any) (any, error) {
	current := root
	for _, segment := range path {
		child, err := containerChild(current, segment)
		if err != nil {
			return nil, err
		}
		current = child
	}
	return current, nil
}

func setPath(root any, path []any, value any) (any, error) {
	if len(path) == 0 {
		return value, nil
	}
	parent, err := applyPath(root, path[:len(path)-1])
	if err != nil {
		return nil, err
	}
	segment := path[len(path)-1]
	key, index, isIndex, err := pathSegment(segment)
	if err != nil {
		return nil, err
	}
	switch typed := parent.(type) {
	case JSONObject:
		if isIndex {
			key = strconv.Itoa(index)
		}
		typed[key] = value
	case map[string]any:
		if isIndex {
			key = strconv.Itoa(index)
		}
		typed[key] = value
	case []any:
		if !isIndex || index < 0 || index >= len(typed) {
			return nil, newError(msgDeltaSetIndexRange, index)
		}
		typed[index] = value
	default:
		return nil, newError(msgDeltaSetTarget)
	}
	return root, nil
}

func deletePath(root any, path []any) (any, error) {
	if len(path) == 0 {
		return nil, newError(msgDeltaDeleteEmpty)
	}
	return deleteRecursive(root, path)
}

func deleteRecursive(container any, path []any) (any, error) {
	segment := path[0]
	key, index, isIndex, err := pathSegment(segment)
	if err != nil {
		return nil, err
	}
	if len(path) > 1 {
		switch typed := container.(type) {
		case JSONObject:
			if isIndex {
				key = strconv.Itoa(index)
			}
			child, ok := typed[key]
			if !ok {
				return nil, newError(msgDeltaDeleteMissing)
			}
			updated, err := deleteRecursive(child, path[1:])
			if err != nil {
				return nil, err
			}
			typed[key] = updated
		case map[string]any:
			if isIndex {
				key = strconv.Itoa(index)
			}
			child, ok := typed[key]
			if !ok {
				return nil, newError(msgDeltaDeleteMissing)
			}
			updated, err := deleteRecursive(child, path[1:])
			if err != nil {
				return nil, err
			}
			typed[key] = updated
		case []any:
			if !isIndex || index < 0 || index >= len(typed) {
				return nil, newError(msgDeltaDeleteIndexRange, index)
			}
			updated, err := deleteRecursive(typed[index], path[1:])
			if err != nil {
				return nil, err
			}
			typed[index] = updated
		default:
			return nil, newError(msgDeltaDeleteTarget)
		}
		return container, nil
	}
	switch typed := container.(type) {
	case JSONObject:
		if isIndex {
			key = strconv.Itoa(index)
		}
		delete(typed, key)
		return typed, nil
	case map[string]any:
		if isIndex {
			key = strconv.Itoa(index)
		}
		delete(typed, key)
		return typed, nil
	case []any:
		if !isIndex || index < 0 || index >= len(typed) {
			return nil, newError(msgDeltaDeleteIndexRange, index)
		}
		return append(typed[:index], typed[index+1:]...), nil
	default:
		return nil, newError(msgDeltaDeleteTarget)
	}
}

// applyOps applies one decoded Chord delta batch to a JSON value.
func applyOps(target any, ops []Op) (any, error) {
	root := cloneJSON(target)
	for _, operation := range ops {
		if len(operation) == 0 {
			return nil, newError(msgDeltaOpEmpty)
		}
		verb, err := asString(operation[0])
		if err != nil {
			return nil, err
		}
		switch verb {
		case "r":
			if len(operation) != 2 {
				return nil, newError(msgDeltaRArity)
			}
			root = cloneJSON(operation[1])
		case "s":
			if len(operation) != 3 {
				return nil, newError(msgDeltaSArity)
			}
			path, err := asPath(operation[1])
			if err != nil {
				return nil, err
			}
			root, err = setPath(root, path, cloneJSON(operation[2]))
			if err != nil {
				return nil, err
			}
		case "d":
			if len(operation) != 2 {
				return nil, newError(msgDeltaDArity)
			}
			root, err = deletePath(root, mustPath(operation[1]))
			if err != nil {
				return nil, err
			}
		case "a":
			if len(operation) != 3 {
				return nil, newError(msgDeltaAArity)
			}
			path := mustPath(operation[1])
			parent, err := applyPath(root, path[:len(path)-1])
			if err != nil {
				return nil, err
			}
			text, err := asString(operation[2])
			if err != nil {
				return nil, err
			}
			if err := appendAt(parent, path[len(path)-1], text); err != nil {
				return nil, err
			}
		case "t":
			if len(operation) != 3 {
				return nil, newError(msgDeltaTArity)
			}
			path := mustPath(operation[1])
			parent, err := applyPath(root, path[:len(path)-1])
			if err != nil {
				return nil, err
			}
			count, err := asInt(operation[2])
			if err != nil {
				return nil, err
			}
			if err := truncateAt(parent, path[len(path)-1], count); err != nil {
				return nil, err
			}
		case "p":
			if len(operation) != 5 {
				return nil, newError(msgDeltaPArity)
			}
			path := mustPath(operation[1])
			start, err := asInt(operation[2])
			if err != nil {
				return nil, err
			}
			remove, err := asInt(operation[3])
			if err != nil {
				return nil, err
			}
			items, err := asJSONArray(operation[4])
			if err != nil {
				return nil, err
			}
			array, err := applyPath(root, path)
			if err != nil {
				return nil, err
			}
			slice, ok := array.([]any)
			if !ok {
				return nil, newError(msgDeltaPTarget)
			}
			if start < 0 || start > len(slice) || remove < 0 || start+remove > len(slice) {
				return nil, newError(msgDeltaPRange)
			}
			replacement := make([]any, 0, len(slice)-remove+len(items))
			replacement = append(replacement, slice[:start]...)
			for _, item := range items {
				replacement = append(replacement, cloneJSON(item))
			}
			replacement = append(replacement, slice[start+remove:]...)
			if err := replaceAt(root, path, replacement); err != nil {
				return nil, err
			}
		case "m":
			if len(operation) != 3 {
				return nil, newError(msgDeltaMArity)
			}
			path := mustPath(operation[1])
			permutation, err := asJSONArray(operation[2])
			if err != nil {
				return nil, err
			}
			array, err := applyPath(root, path)
			if err != nil {
				return nil, err
			}
			slice, ok := array.([]any)
			if !ok || len(slice) != len(permutation) {
				return nil, newError(msgDeltaMPermutationLength)
			}
			previous := append([]any(nil), slice...)
			for i, rawIndex := range permutation {
				index, err := asInt(rawIndex)
				if err != nil || index < 0 || index >= len(previous) {
					return nil, newError(msgDeltaMPermutationIndex)
				}
				slice[i] = previous[index]
			}
		default:
			return nil, newError(msgUnknownDeltaOp, verb)
		}
	}
	return root, nil
}

func mustPath(value any) []any {
	path, _ := asPath(value)
	if path == nil {
		return nil
	}
	return path
}

func replaceAt(root any, path []any, value any) error {
	if len(path) == 0 {
		return newError(msgCannotReplaceRoot)
	}
	parent, err := applyPath(root, path[:len(path)-1])
	if err != nil {
		return err
	}
	segment := path[len(path)-1]
	key, index, isIndex, err := pathSegment(segment)
	if err != nil {
		return err
	}
	switch typed := parent.(type) {
	case JSONObject:
		if isIndex {
			key = strconv.Itoa(index)
		}
		typed[key] = value
	case map[string]any:
		if isIndex {
			key = strconv.Itoa(index)
		}
		typed[key] = value
	case []any:
		if !isIndex || index < 0 || index >= len(typed) {
			return newError(msgDeltaReplaceIndex)
		}
		typed[index] = value
	default:
		return newError(msgDeltaReplaceTarget)
	}
	return nil
}

func appendAt(parent any, segment any, text string) error {
	key, index, isIndex, err := pathSegment(segment)
	if err != nil {
		return err
	}
	switch typed := parent.(type) {
	case JSONObject:
		if isIndex {
			key = strconv.Itoa(index)
		}
		current, ok := typed[key].(string)
		if !ok {
			return newError(msgDeltaAppendTarget)
		}
		typed[key] = current + text
	case map[string]any:
		if isIndex {
			key = strconv.Itoa(index)
		}
		current, ok := typed[key].(string)
		if !ok {
			return newError(msgDeltaAppendTarget)
		}
		typed[key] = current + text
	case []any:
		if !isIndex || index < 0 || index >= len(typed) {
			return newError(msgDeltaAppendIndex)
		}
		current, ok := typed[index].(string)
		if !ok {
			return newError(msgDeltaAppendTarget)
		}
		typed[index] = current + text
	default:
		return newError(msgDeltaAppendContainer)
	}
	return nil
}

func truncateAt(parent any, segment any, count int) error {
	key, index, isIndex, err := pathSegment(segment)
	if err != nil {
		return err
	}
	cut := func(current string) string {
		runes := []rune(current)
		if count < 0 {
			count = 0
		}
		if count > len(runes) {
			count = len(runes)
		}
		return string(runes[count:])
	}
	switch typed := parent.(type) {
	case JSONObject:
		if isIndex {
			key = strconv.Itoa(index)
		}
		current, ok := typed[key].(string)
		if !ok {
			return newError(msgDeltaTruncateTarget)
		}
		typed[key] = cut(current)
	case map[string]any:
		if isIndex {
			key = strconv.Itoa(index)
		}
		current, ok := typed[key].(string)
		if !ok {
			return newError(msgDeltaTruncateTarget)
		}
		typed[key] = cut(current)
	case []any:
		if !isIndex || index < 0 || index >= len(typed) {
			return newError(msgDeltaTruncateIndex)
		}
		current, ok := typed[index].(string)
		if !ok {
			return newError(msgDeltaTruncateTarget)
		}
		typed[index] = cut(current)
	default:
		return newError(msgDeltaTruncateContainer)
	}
	return nil
}
