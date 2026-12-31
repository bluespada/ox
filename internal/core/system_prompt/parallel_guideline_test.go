package system_prompt

import (
	"strings"
	"testing"
)

func TestShouldGuideParallelCallsWithPromiseAll(t *testing.T) {
	tool := CodemodeModelTool()
	found := false
	for _, g := range tool.Guidelines {
		if strings.Contains(g, "Promise.all") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no guideline mentions Promise.all: %v", tool.Guidelines)
	}
}

func TestShouldGuideParallelCallsWithTryCatch(t *testing.T) {
	tool := CodemodeModelTool()
	found := false
	for _, g := range tool.Guidelines {
		if strings.Contains(g, "try/catch") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no guideline mentions try/catch: %v", tool.Guidelines)
	}
}
