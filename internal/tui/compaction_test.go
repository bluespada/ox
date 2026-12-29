package tui

import (
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/threads"
)

func TestShouldMapCompactionTranscriptRows(t *testing.T) {
	rows := []protocol.TranscriptItem{
		{Kind: protocol.TranscriptCompaction, Text: "## Goal\nkeep", TokensBefore: 12000, TokensAfter: 3200},
	}

	got := transcriptItems(rows)

	want := []threads.Item{
		{Kind: threads.KindCompaction, Text: "## Goal\nkeep", TokensBefore: 12000, TokensAfter: 3200},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("transcriptItems() = %+v, want %+v", got, want)
	}
}

func TestShouldHandleCompactionEventsOnTheAgentChannel(t *testing.T) {
	app := NewTUI(&Options{})
	app.Threads.SetItems([]threads.Item{
		{Kind: threads.KindUser, Text: "one"},
		{Kind: threads.KindUser, Text: "two"},
		{Kind: threads.KindUser, Text: "three"},
	})
	send := func(topic protocol.Topic, payload protocol.CompactionPayload) {
		envelope := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: topic}
		marshaled := envelope.Marshal(payload)
		app.handleEnvelope(&marshaled)
	}

	send(protocol.TopicCompactionStart, protocol.CompactionPayload{Reason: "manual"})
	send(protocol.TopicCompactionResult, protocol.CompactionPayload{
		Reason:       "manual",
		TokensBefore: 12000,
		TokensAfter:  3200,
		DropRows:     2,
		Summary:      "## Goal\nkeep",
	})
	send(protocol.TopicCompactionEnd, protocol.CompactionPayload{Reason: "manual"})

	want := []threads.Item{
		{Kind: threads.KindUser, Text: "three"},
		{Kind: threads.KindCompaction, TokensBefore: 12000, TokensAfter: 3200, Text: "## Goal\nkeep"},
	}
	if got := app.Threads.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Snapshot() = %+v, want %+v", got, want)
	}
}
