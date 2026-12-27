package resolve

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// toolCallDirName is the directory under RuntimeDir that holds the full
// outputs of tool calls whose model-facing text was truncated.
const toolCallDirName = "tools-call-id"

// ToolLogFile returns the path where the full output of one tool call is
// written when the text sent to the model is cut: RuntimeDir/tools-call-id/
// <call id>/<function name>.log. The call id directory keeps the functions of
// one call together and the function name keeps several functions of the same
// call apart. The directory is created 0700.
func (r Resolver) ToolLogFile(callID, functionName string) (string, error) {
	dir := filepath.Join(r.RuntimeDir(), toolCallDirName, toolPathSegment(callID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("resolve: tool log dir: %w", err)
	}
	return filepath.Join(dir, toolPathSegment(functionName)+".log"), nil
}

// ToolLogFile resolves the tool log path with the default home.
func ToolLogFile(callID, functionName string) (string, error) {
	r, err := Default()
	if err != nil {
		return "", err
	}
	return r.ToolLogFile(callID, functionName)
}

// toolPathSegment keeps a call id or function name safe as one path segment:
// letters, digits, dot, dash, and underscore pass, everything else becomes an
// underscore, and an empty or dot-only value falls back to "unknown".
func toolPathSegment(value string) string {
	if value == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if strings.Trim(out, ".") == "" {
		return "unknown"
	}
	return out
}
