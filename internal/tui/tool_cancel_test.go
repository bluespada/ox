package tui

import (
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/threads"
)

func sendToolEnvelope(app *App, topic protocol.Topic, ev protocol.TurnEvent) {
	envelope := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: topic}
	marshaled := envelope.Marshal(ev)
	app.handleEnvelope(&marshaled)
}

func TestShouldMarkTheToolRowCanceledWhenToolCallCanceledArrives(t *testing.T) {
	app := NewTUI(&Options{})
	sendToolEnvelope(app, protocol.TopicToolCallStart, protocol.TurnEvent{Topic: protocol.TopicToolCallStart, Name: "codemode"})
	sendToolEnvelope(app, protocol.TopicToolCallCanceled, protocol.TurnEvent{Topic: protocol.TopicToolCallCanceled, Name: "codemode", Canceled: true})

	items := app.Threads.Snapshot()
	if len(items) != 1 || items[0].Kind != threads.KindTool || !items[0].Canceled || items[0].Running || items[0].Failed {
		t.Fatalf("Snapshot() = %+v, want one finished canceled tool row", items)
	}
}

func TestShouldLeaveTheToolRowRunningWhenCanceledNamesAnotherTool(t *testing.T) {
	app := NewTUI(&Options{})
	sendToolEnvelope(app, protocol.TopicToolCallStart, protocol.TurnEvent{Topic: protocol.TopicToolCallStart, Name: "codemode"})
	sendToolEnvelope(app, protocol.TopicToolCallCanceled, protocol.TurnEvent{Topic: protocol.TopicToolCallCanceled, Name: "other", Canceled: true})

	items := app.Threads.Snapshot()
	if len(items) != 1 || !items[0].Running || items[0].Canceled {
		t.Fatalf("Snapshot() = %+v, want the codemode row still running and not canceled", items)
	}
}
