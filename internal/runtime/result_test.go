package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// wrapped turns a script whose trailing expression is its result into one that
// returns it inside the object codemode requires, matching the completion
// value Eval used: a trailing expression becomes the returned value, and a
// script with its own return keeps its body.
func wrapped(code string) string {
	trimmed := strings.TrimSpace(code)
	if strings.Contains(trimmed, "return ") {
		return "const __value = await (async () => {\n" + trimmed + "\n})()\nreturn {value: __value}"
	}
	if trailingStatement(trimmed) {
		return trimmed + "\n;({})"
	}
	prefix, tail := "", trimmed
	if at := strings.LastIndex(trimmed, ";"); at >= 0 {
		prefix = trimmed[:at+1]
		tail = strings.TrimSpace(trimmed[at+1:])
	}
	// Assigned through globalThis so a top-level var or function declared in
	// prefix stays global across calls, as it did under Eval.
	return prefix + "\nglobalThis.__codemode_test = (" + tail + "); ({value: globalThis.__codemode_test})"
}

// trailingStatement reports whether code ends in a statement rather than an
// expression, so wrapping it in a return would be a syntax error.
func trailingStatement(code string) bool {
	_, tail := code, code
	if at := strings.LastIndex(code, ";"); at >= 0 {
		tail = strings.TrimSpace(code[at+1:])
	}
	for _, keyword := range []string{"while", "for", "if", "const", "let", "var", "throw", "try", "switch", "function", "class", "{", "return"} {
		if tail == keyword || strings.HasPrefix(tail, keyword+" ") || strings.HasPrefix(tail, keyword+"(") || strings.HasPrefix(tail, keyword+"{") {
			return true
		}
	}
	return tail == ""
}

// callValue runs code through tool and returns the script's value rendered the
// way Eval renders it: strings verbatim, other values as JSON.
func callValue(t *testing.T, tool *CodemodeTool, code string) (string, error) {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"code": wrapped(code), "status": "s"})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	got, err := tool.Call(context.Background(), raw)
	if err != nil {
		return "", err
	}
	rawValue := fieldOf(t, got)
	var text string
	if json.Unmarshal([]byte(rawValue), &text) == nil {
		return text, nil
	}
	return rawValue, nil
}

// fieldOf decodes the "value" field of a codemode result envelope.
// A script that ends in a statement (wrapped emits `;({})`) returns no
// value; fieldOf then yields "" and callers must not read a value from it.
// That is exactly what the statement-seeding tests do: they assert VM
// state or runtime identity next, never the returned value. Fataling here
// only hides that legitimate shape.
func fieldOf(t *testing.T, got string) string {
	t.Helper()
	var parsed struct {
		Result map[string]json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("result %q is not a codemode envelope: %v", got, err)
	}
	return string(parsed.Result["value"])
}

// callsOf decodes the nested calls of a codemode result envelope.
func callsOf(t *testing.T, got string) []CallRecord {
	t.Helper()
	var parsed CodemodeResult
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("result %q is not a codemode envelope: %v", got, err)
	}
	return parsed.Calls
}
