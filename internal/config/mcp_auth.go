package config

import (
	"encoding/json"
	"fmt"
	"strings"
)

type rawMCPAuth struct {
	Provider string `json:"provider"`
}

// parseMCPAuthProvider reads the auth field: an object naming the ox provider
// whose credential is sent as bearer. Absent leaves the server without one.
func parseMCPAuthProvider(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var decl rawMCPAuth
	if err := json.Unmarshal(raw, &decl); err != nil {
		return "", fmt.Errorf("auth: want an object with a provider name")
	}
	provider := strings.TrimSpace(decl.Provider)
	if provider == "" {
		return "", fmt.Errorf("auth: provider must be a provider name")
	}
	return provider, nil
}

// parseMCPProtocol reads the protocol field: auto when absent, else the
// stateless 2026-07-28 revision.
func parseMCPProtocol(declared string) (string, error) {
	value := strings.TrimSpace(declared)
	if value == "" || strings.EqualFold(value, ProtocolAuto) {
		return ProtocolAuto, nil
	}
	if value == ProtocolStateless2026 {
		return ProtocolStateless2026, nil
	}
	return "", fmt.Errorf("protocol %q: use auto or %s", declared, ProtocolStateless2026)
}
