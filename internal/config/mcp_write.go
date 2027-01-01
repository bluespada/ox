package config

import (
	"encoding/json"
	"fmt"
)

// mcpServersObject returns the object that holds server entries: the top
// level for a flat file, or the sole "mcpServers" value for a wrapped one.
// It mirrors loadMCPFile, so writes land where reads look.
func mcpServersObject(obj rawObject) (rawObject, bool) {
	if len(obj) != 1 {
		return obj, false
	}
	wrapped, ok := obj["mcpServers"]
	if !ok {
		return obj, false
	}
	inner, ok := asObject(wrapped)
	if !ok {
		return obj, false
	}
	return inner, true
}

func marshalEntry(obj rawObject, name, key string, value json.RawMessage) (rawObject, error) {
	servers, wrapped := mcpServersObject(obj)
	raw, ok := servers[name]
	if !ok {
		return nil, fmt.Errorf("__missing__")
	}
	var entry map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, err
	}
	entry[key] = value
	next, err := json.Marshal(entry)
	if err != nil {
		return nil, err
	}
	servers[name] = next
	if wrapped {
		outer, err := json.Marshal(servers)
		if err != nil {
			return nil, err
		}
		obj["mcpServers"] = outer
	}
	return obj, nil
}

// SetMCPEnabled rewrites only the enabled key of one server's entry in the
// file at path, leaving every other key and every other server untouched. The
// entry must already exist: enabling a server the file does not declare says
// nothing about where to put it.
func SetMCPEnabled(path, name string, on bool) error {
	obj, err := readRawObject(path)
	if err != nil {
		return err
	}
	value, err := json.Marshal(on)
	if err != nil {
		return fmt.Errorf("config: encode enabled: %w", err)
	}
	servers, wrapped := mcpServersObject(obj)
	if _, ok := servers[name]; !ok {
		return fmt.Errorf("mcp: no server named %q in %s", name, path)
	}
	next, err := marshalEntry(obj, name, "enabled", value)
	if err != nil {
		return fmt.Errorf("config: parse mcp entry %q: %w", name, err)
	}
	_ = wrapped
	return writeRawObject(path, next)
}

// SetMCPDeferred rewrites only the deferred key of one server's entry: a bool
// for the whole server, or an object of per-tool booleans when overrides are
// given.
func SetMCPDeferred(path, name string, all bool, toolsOverride map[string]bool) error {
	obj, err := readRawObject(path)
	if err != nil {
		return err
	}
	var value any = all
	if len(toolsOverride) > 0 {
		value = toolsOverride
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("config: encode deferred: %w", err)
	}
	servers, _ := mcpServersObject(obj)
	if _, ok := servers[name]; !ok {
		return fmt.Errorf("mcp: no server named %q in %s", name, path)
	}
	next, err := marshalEntry(obj, name, "deferred", encoded)
	if err != nil {
		return fmt.Errorf("config: parse mcp entry %q: %w", name, err)
	}
	return writeRawObject(path, next)
}
