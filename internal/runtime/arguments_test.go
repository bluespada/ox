package runtime

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

func argumentTestDefinition() *tools.FunctionDefinition {
	return &tools.FunctionDefinition{
		Name: "search",
		Parameters: []protocol.Property{
			protocol.Required("query", "", protocol.String()),
			protocol.Optional("limit", "", protocol.Integer()),
		},
		Returns: protocol.String(),
	}
}

func TestShouldPassArgumentsThroughWhenRequiredParameterIsPresent(t *testing.T) {
	got, err := ValidateArguments(argumentTestDefinition(), map[string]any{"query": "cats"})
	if err != nil {
		t.Fatalf("ValidateArguments() error = %v", err)
	}
	if got["query"] != "cats" || len(got) != 1 {
		t.Fatalf("ValidateArguments() = %v, want {query: cats}", got)
	}
}

func TestShouldRejectArgumentsWhenRequiredParameterIsMissing(t *testing.T) {
	_, err := ValidateArguments(argumentTestDefinition(), map[string]any{})
	if !errors.Is(err, tools.ErrInvalidArguments) {
		t.Fatalf("ValidateArguments() error = %v, want ErrInvalidArguments", err)
	}
	if !strings.Contains(err.Error(), "query is required") {
		t.Fatalf("ValidateArguments() error = %v, want query required message", err)
	}
}

func TestShouldRejectArgumentsWhenUnknownKeyIsPresent(t *testing.T) {
	_, err := ValidateArguments(argumentTestDefinition(), map[string]any{"query": "cats", "extra": true})
	if !errors.Is(err, tools.ErrInvalidArguments) {
		t.Fatalf("ValidateArguments() error = %v, want ErrInvalidArguments", err)
	}
	if !strings.Contains(err.Error(), "extra") {
		t.Fatalf("ValidateArguments() error = %v, want the unknown key named", err)
	}
}

func TestShouldRejectArgumentsWhenKindMismatches(t *testing.T) {
	_, err := ValidateArguments(argumentTestDefinition(), map[string]any{"query": float64(5)})
	if !errors.Is(err, tools.ErrInvalidArguments) {
		t.Fatalf("ValidateArguments() error = %v, want ErrInvalidArguments", err)
	}
	if !strings.Contains(err.Error(), "query") {
		t.Fatalf("ValidateArguments() error = %v, want the parameter named", err)
	}
}

func TestShouldAcceptIntegerWhenValueIsWholeNumber(t *testing.T) {
	got, err := ValidateArguments(argumentTestDefinition(), map[string]any{"query": "cats", "limit": float64(3)})
	if err != nil {
		t.Fatalf("ValidateArguments() error = %v", err)
	}
	if got["limit"] != float64(3) {
		t.Fatalf("ValidateArguments() limit = %v, want 3", got["limit"])
	}
}

func TestShouldRejectIntegerWhenValueIsFractional(t *testing.T) {
	_, err := ValidateArguments(argumentTestDefinition(), map[string]any{"query": "cats", "limit": 1.5})
	if !errors.Is(err, tools.ErrInvalidArguments) {
		t.Fatalf("ValidateArguments() error = %v, want ErrInvalidArguments", err)
	}
}

func TestShouldAcceptValueWhenItIsInEnum(t *testing.T) {
	definition := &tools.FunctionDefinition{
		Name: "mode",
		Parameters: []protocol.Property{
			{Name: "mode", Required: true, Value: protocol.Value{Kind: protocol.KindString, Enum: []any{"fast", "slow"}}},
		},
		Returns: protocol.String(),
	}

	got, err := ValidateArguments(definition, map[string]any{"mode": "fast"})
	if err != nil {
		t.Fatalf("ValidateArguments() error = %v", err)
	}
	if got["mode"] != "fast" {
		t.Fatalf("ValidateArguments() mode = %v, want fast", got["mode"])
	}
}

func TestShouldRejectValueWhenItIsOutsideEnum(t *testing.T) {
	definition := &tools.FunctionDefinition{
		Name: "mode",
		Parameters: []protocol.Property{
			{Name: "mode", Required: true, Value: protocol.Value{Kind: protocol.KindString, Enum: []any{"fast", "slow"}}},
		},
		Returns: protocol.String(),
	}

	_, err := ValidateArguments(definition, map[string]any{"mode": "medium"})
	if !errors.Is(err, tools.ErrInvalidArguments) {
		t.Fatalf("ValidateArguments() error = %v, want ErrInvalidArguments", err)
	}
}

func TestShouldFillDefaultWhenOptionalParameterIsAbsent(t *testing.T) {
	definition := &tools.FunctionDefinition{
		Name: "paged",
		Parameters: []protocol.Property{
			{Name: "limit", Value: protocol.Value{Kind: protocol.KindInteger, Default: 20}},
		},
		Returns: protocol.String(),
	}

	got, err := ValidateArguments(definition, map[string]any{})
	if err != nil {
		t.Fatalf("ValidateArguments() error = %v", err)
	}
	if got["limit"] != 20 {
		t.Fatalf("ValidateArguments() limit = %v, want 20", got["limit"])
	}
}

func TestShouldRejectArrayWhenItemKindMismatches(t *testing.T) {
	definition := &tools.FunctionDefinition{
		Name: "tag",
		Parameters: []protocol.Property{
			protocol.Required("names", "", protocol.Array(protocol.String())),
		},
		Returns: protocol.String(),
	}

	_, err := ValidateArguments(definition, map[string]any{"names": []any{"a", float64(1)}})
	if !errors.Is(err, tools.ErrInvalidArguments) {
		t.Fatalf("ValidateArguments() error = %v, want ErrInvalidArguments", err)
	}
}

func TestShouldRejectPromiseWhenRequiredArgumentMissing(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, concatTool{})

	_, err := tool.Call(t.Context(), json.RawMessage(`{"code":"await concat()","status":"missing"}`))
	if err == nil || !strings.Contains(err.Error(), "left is required") {
		t.Fatalf("Call() error = %v, want left required error", err)
	}
}
