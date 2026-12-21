package runtime

import (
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

func TestShouldFloorQuotaWhenBudgetIsNotDivisible(t *testing.T) {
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
	registry := NewToolRegistry()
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
	registry := NewToolRegistry()
	registry.Register(concatTool{})

	if got := countToolCalls("1 + 1", registry); got != 1 {
		t.Fatalf("countToolCalls() = %d, want 1", got)
	}
}
