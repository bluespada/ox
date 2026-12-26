package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

func TestShouldRankToolByQueryWhenRegistrySearchCalled(t *testing.T) {
	registry := NewFunctionRegistry()
	registry.Register(concatTool{})
	registry.Register(fileReadTool{})

	matches := registry.Search("read file contents", 5)
	if len(matches) == 0 || matches[0].Name != "file_read" {
		t.Fatalf("Search() = %+v, want file_read first", matches)
	}
}

func TestShouldReturnToolSignatureWhenToolsSearchCalledFromCodemode(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, fileReadTool{})

	got, err := tool.Call(context.Background(), json.RawMessage(`{"code":"(await tools_search(\"read file\"))[0].name","status":"search"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "file_read" {
		t.Fatalf("Call() = %q, want file_read", got)
	}
}

func TestShouldRejectEmptyQueryWhenToolsSearchCalled(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"await tools_search(\"\")","status":"search"}`))
	if err == nil || !strings.Contains(err.Error(), "query is required") {
		t.Fatalf("Call() error = %v, want query required error", err)
	}
}

type fileReadTool struct{}

func (fileReadTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        "file_read",
		Description: "Read file contents from disk",
		Parameters: []protocol.Property{
			protocol.Required("path", "Path to the file to read.", protocol.String()),
		},
		Returns: protocol.String(),
	}
}

func (fileReadTool) Call(context.Context, json.RawMessage) (any, error) {
	return "content", nil
}
