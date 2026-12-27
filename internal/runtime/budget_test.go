package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestShouldSplitBudgetEvenlyWhenToolCallsCounted(t *testing.T) {
	budget := NewOutputBudget(100, 2)

	first := budget.Limit(strings.Repeat("a", 20)).(string)
	if first != strings.Repeat("a", 20) {
		t.Fatalf("first result = %q, want unchanged 20 chars", first)
	}
	second := budget.Limit(strings.Repeat("b", 100)).(string)
	if strings.Count(second, "b") != 50 {
		t.Fatalf("second result kept %d b chars, want 50", strings.Count(second, "b"))
	}
}

func TestShouldFloorTheQuotaWhenBudgetIsNotDivisible(t *testing.T) {
	budget := NewOutputBudget(100, 3)

	got := budget.Limit(strings.Repeat("x", 100)).(string)
	if strings.Count(got, "x") != 33 {
		t.Fatalf("kept %d x chars, want floor(100/3)=33", strings.Count(got, "x"))
	}
}

func TestShouldReturnEmptyOutputWhenBudgetIsSpent(t *testing.T) {
	budget := NewOutputBudget(10, 1)

	budget.Limit(strings.Repeat("a", 10))
	if got := budget.Limit("tail").(string); got != "" {
		t.Fatalf("Limit() = %q, want empty after budget spent", got)
	}
}

func TestShouldLeaveOutputUnchangedWhenBudgetDisabled(t *testing.T) {
	budget := NewOutputBudget(0, 1)

	if got := budget.Limit("abcdef").(string); got != "abcdef" {
		t.Fatalf("Limit() = %q, want unchanged", got)
	}
}

func TestShouldCountToolCallSitesWhenCodeHasCommentsAndStrings(t *testing.T) {
	registry := NewFunctionRegistry()
	registry.Register(concatTool{})
	registry.Register(fileReadTool{})

	code := `await file_read("a");
await concat("x", "y");
await file_read("b");
// file_read("comment")
const text = "file_read()";
`
	if got := countToolCalls(code, registry); got != 3 {
		t.Fatalf("countToolCalls() = %d, want 3", got)
	}
}

func TestShouldCountOneCallWhenCodeHasNoToolCalls(t *testing.T) {
	registry := NewFunctionRegistry()
	registry.Register(concatTool{})

	if got := countToolCalls("1 + 1", registry); got != 1 {
		t.Fatalf("countToolCalls() = %d, want 1", got)
	}
}

func TestShouldShareOneOutputBudgetAcrossToolCallsOfOneCodemodeCall(t *testing.T) {
	options := DefaultOptions()
	options.MaxOutputChars = 100
	tool := NewCodemodeTool(&options, nil, longStringTool{})
	code := `const a = await long_string(); const b = await long_string(); [a, b]`
	raw, err := json.Marshal(map[string]string{"code": code, "status": "two calls"})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	got, err := tool.Call(context.Background(), raw)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if strings.Count(got, "Output truncated") != 2 {
		t.Fatalf("Call() = %q, want both calls truncated", got)
	}
	if strings.Count(got, "x") != 100 {
		t.Fatalf("Call() kept %d x chars, want floor(100/2)=50 per call", strings.Count(got, "x"))
	}
}

func TestShouldStartAFreshOutputBudgetForEachCodemodeCall(t *testing.T) {
	options := DefaultOptions()
	options.MaxOutputChars = 80
	tool := NewCodemodeTool(&options, nil, longStringTool{})
	raw := json.RawMessage(`{"code":"await long_string()","status":"one call"}`)

	for i := 0; i < 2; i++ {
		got, err := tool.Call(context.Background(), raw)
		if err != nil {
			t.Fatalf("Call() %d error = %v", i, err)
		}
		if strings.Count(got, "x") != 80 {
			t.Fatalf("call %d kept %d x chars, want 80 from a fresh budget", i, strings.Count(got, "x"))
		}
	}
}
