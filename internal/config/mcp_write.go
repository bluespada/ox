package config

import (
	"encoding/json"
	"fmt"
)

// SetMCPEnabled rewrites only the enabled key of one server's entry in the
// file at path, leaving every other key and every other server untouched. The
// entry must already exist: enabling a server the file does not declare says
// nothing about where to put it.
func SetMCPEnabled(path, name string, on bool) error {
	obj, err := readRawObject(path)
	if err != nil {
		return err
	}
	raw, ok := obj[name]
	if !ok {
		return fmt.Errorf("mcp: no server named %q in %s", name, path)
	}
	var entry map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entry); err != nil {
		return fmt.Errorf("config: parse mcp entry %q: %w", name, err)
	}
	value, err := json.Marshal(on)
	if err != nil {
		return fmt.Errorf("config: encode enabled: %w", err)
	}
	entry["enabled"] = value
	next, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("config: encode mcp entry %q: %w", name, err)
	}
	obj[name] = next
	return writeRawObject(path, obj)
}

// SetMCPDeferred rewrites only the deferred key of one server's entry: a bool
// for the whole server, or an object of per-tool booleans when overrides are
// given.
func SetMCPDeferred(path, name string, all bool, toolsOverride map[string]bool) error {
	obj, err := readRawObject(path)
	if err != nil {
		return err
	}
	raw, ok := obj[name]
	if !ok {
		return fmt.Errorf("mcp: no server named %q in %s", name, path)
	}
	var entry map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entry); err != nil {
		return fmt.Errorf("config: parse mcp entry %q: %w", name, err)
	}
	var value any = all
	if len(toolsOverride) > 0 {
		value = toolsOverride
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("config: encode deferred: %w", err)
	}
	entry["deferred"] = encoded
	next, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("config: encode mcp entry %q: %w", name, err)
	}
	obj[name] = next
	return writeRawObject(path, obj)
}
