package tui

import (
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/threads"
)

func TestShouldGroupInnerToolEventsIntoTheCodemodeRow(t *testing.T) {
	app := NewTUI(&Options{})
	sendToolEnvelope(app, protocol.TopicToolCallStart, protocol.TurnEvent{Topic: protocol.TopicToolCallStart, Name: "codemode", Arguments: []byte(`{"code":"await shell('ls')"}`)})
	sendToolEnvelope(app, protocol.TopicToolStart, protocol.TurnEvent{Topic: protocol.TopicToolStart, Name: "shell", Arguments: []byte(`{"command":"ls"}`)})
	sendToolEnvelope(app, protocol.TopicToolEnd, protocol.TurnEvent{Topic: protocol.TopicToolEnd, Name: "shell", Result: "out", DurationMs: 30})

	items := app.Threads.Snapshot()
	if len(items) != 1 || items[0].Calls == nil {
		t.Fatalf("Snapshot() = %+v, want one grouped row", items)
	}
	calls := items[0].Calls.Calls
	if len(calls) != 2 || calls[1].Name != "shell" || calls[1].DurationMs != 30 || calls[1].Running {
		t.Fatalf("calls = %+v, want the finished shell call with 30ms", calls)
	}
}

func TestShouldKeepTheToolRowDurationWhenToolCallEndCarriesOne(t *testing.T) {
	app := NewTUI(&Options{})
	sendToolEnvelope(app, protocol.TopicToolCallStart, protocol.TurnEvent{Topic: protocol.TopicToolCallStart, Name: "codemode"})
	sendToolEnvelope(app, protocol.TopicToolCallEnd, protocol.TurnEvent{Topic: protocol.TopicToolCallEnd, Name: "codemode", Result: "ok", DurationMs: 700})

	items := app.Threads.Snapshot()
	if len(items) != 1 || items[0].DurationMs != 700 {
		t.Fatalf("Snapshot() = %+v, want the row to carry 700ms", items)
	}
	if items[0].Kind != threads.KindTool {
		t.Fatalf("Kind = %v, want a tool row", items[0].Kind)
	}
}

func TestShouldCarryToolDurationFromAReplayedTranscriptRow(t *testing.T) {
	items := transcriptItems([]protocol.TranscriptItem{{Kind: protocol.TranscriptTool, Name: "read", Text: "ok", ToolMs: 700}})
	if len(items) != 1 || items[0].DurationMs != 700 {
		t.Fatalf("transcriptItems = %+v, want the row to keep 700ms", items)
	}
}
