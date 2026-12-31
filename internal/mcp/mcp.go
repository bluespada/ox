package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/bluespada/ox/internal/logger"
)

// logScope is the MCP layer's logger. Messages must never carry secrets,
// URLs with credentials, headers, or tool arguments: names, statuses,
// counts, and durations only. Errors reach the log through Redactor.Text.
var logScope = logger.NewScope("mcp")

// OpcodePrefix starts every MCP opcode.
const OpcodePrefix = "mcp__"

const sep = "__"
const maxNamespace = 48

// Namespace reduces a server name to identifier characters.
func Namespace(server string) string {
	var b strings.Builder
	b.Grow(len(server))
	for _, r := range server {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
		default:
			b.WriteByte('_')
		}
		if b.Len() >= maxNamespace {
			break
		}
	}
	name := b.String()
	if name == "" {
		return "server"
	}
	if name[0] >= '0' && name[0] <= '9' {
		name = "s" + name
	}
	return name
}

// ToolOpcode names one server tool: mcp__<server>__<tool>.
func ToolOpcode(server, tool string) string {
	name := sanitizeTool(tool)
	if name == "" {
		name = "tool"
	}
	return OpcodePrefix + Namespace(server) + sep + name
}

// ShortHash is the deterministic collision suffix.
func ShortHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:4])
}

func sanitizeTool(tool string) string {
	var b strings.Builder
	b.Grow(len(tool))
	for _, r := range tool {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}
