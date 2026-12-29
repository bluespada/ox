package tui

import (
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/threads"
)

func TestShouldShowOneAbortNoticeWhenTurnCanceled(t *testing.T) {
	app := NewTUI(&Options{})
	send := func(topic protocol.Topic, payload protocol.TurnEvent) {
		envelope := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: topic}
		marshaled := envelope.Marshal(payload)
		app.handleEnvelope(&marshaled)
	}

	send(protocol.TopicTurnStart, protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi"})
	send(protocol.TopicTextDelta, protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: "partial"})
	send(protocol.TopicTurnCanceled, protocol.TurnEvent{Topic: protocol.TopicTurnCanceled, Error: "canceled"})

	want := []threads.Item{
		{Kind: threads.KindUser, Text: "hi"},
		{Kind: threads.KindAssistant, Text: "partial"},
		{Kind: threads.KindNotice, Level: threads.NoticeWarn, Text: "aborted"},
	}
	if got := app.Threads.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Snapshot() = %+v, want %+v", got, want)
	}
}

func TestShouldNotAddAnAbortNoticeWhenTurnEndsCleanly(t *testing.T) {
	app := NewTUI(&Options{})
	send := func(topic protocol.Topic, payload protocol.TurnEvent) {
		envelope := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: topic}
		marshaled := envelope.Marshal(payload)
		app.handleEnvelope(&marshaled)
	}

	send(protocol.TopicTurnStart, protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi"})
	send(protocol.TopicTurnEnd, protocol.TurnEvent{Topic: protocol.TopicTurnEnd})

	want := []threads.Item{{Kind: threads.KindUser, Text: "hi"}}
	if got := app.Threads.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Snapshot() = %+v, want %+v", got, want)
	}
}

func TestShouldMapProtocolNoticeRowsToTranscriptItems(t *testing.T) {
	rows := []protocol.TranscriptItem{
		{Kind: protocol.TranscriptNotice, Level: protocol.NoticeInfo, Text: "loaded"},
		{Kind: protocol.TranscriptNotice, Level: protocol.NoticeWarn, Text: "aborted"},
		{Kind: protocol.TranscriptNotice, Level: protocol.NoticeError, Text: "boom"},
	}

	got := transcriptItems(rows)

	want := []threads.Item{
		{Kind: threads.KindNotice, Level: threads.NoticeInfo, Text: "loaded"},
		{Kind: threads.KindNotice, Level: threads.NoticeWarn, Text: "aborted"},
		{Kind: threads.KindNotice, Level: threads.NoticeError, Text: "boom"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("transcriptItems() = %+v, want %+v", got, want)
	}
}
