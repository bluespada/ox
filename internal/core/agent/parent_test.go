package agent

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldExposeParentIDOnAgentForSubagentTracking(t *testing.T) {
	child := New("child", &Options{ParentID: "parent"})
	if child.ID() != "child" || child.ParentID() != "parent" {
		t.Fatalf("child ID=%q ParentID=%q, want child/parent", child.ID(), child.ParentID())
	}
	root := New("root", &Options{})
	if root.ParentID() != "" {
		t.Fatalf("root ParentID = %q, want empty", root.ParentID())
	}
}

func TestShouldPropagateParentIDFromTurnToAgent(t *testing.T) {
	var built *Agent
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{Text: "hi", StopReason: protocol.StopReasonStop}),
	}}}
	turn := Turn{
		SessionID: "child",
		ParentID:  "parent",
		Request:   turnRequest(),
		Stream:    script.stream,
		Hooks:     Hooks{OnAgent: func(a *Agent) { built = a }},
	}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if built == nil || built.ParentID() != "parent" {
		t.Fatalf("built agent = %+v, want ParentID parent", built)
	}
}
