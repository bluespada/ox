package protocol

import (
	"testing"
)

func TestShouldRoundTripPayloadThroughMarshalDecode(t *testing.T) {
	ev := (&Envelope{Channel: ChannelTheme, Topic: TopicThemeChanged}).Marshal(ThemePayload{Name: "dracula", Revision: 2})
	var got ThemePayload
	if err := ev.Decode(&got); err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if got.Name != "dracula" || got.Revision != 2 {
		t.Fatalf("payload = %+v, want dracula at revision 2", got)
	}
}

func TestShouldKeepNilPayloadForActionTopic(t *testing.T) {
	ev := (&Envelope{Channel: ChannelActions, Topic: TopicAgentClose}).Marshal(nil)
	if len(ev.Payload) != 0 {
		t.Fatalf("payload = %q, want empty for a nil action payload", ev.Payload)
	}
	var got ActionPayload
	if err := ev.Decode(&got); err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if got.Reason != "" {
		t.Fatalf("decoded reason = %q, want empty", got.Reason)
	}
}

func TestShouldRoundTripSessionPickerPayload(t *testing.T) {
	want := SessionPickerPayload{Open: true, Tab: 1, Items: []SessionSummary{{ID: "s1", Preview: "hi"}}}
	ev := (&Envelope{Channel: ChannelSessions, Topic: TopicSessionsPicker}).Marshal(want)
	var got SessionPickerPayload
	if err := ev.Decode(&got); err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if !got.Open || got.Tab != 1 || len(got.Items) != 1 || got.Items[0].ID != "s1" {
		t.Fatalf("payload = %+v, want the picker payload", got)
	}
}

func TestShouldRoundTripModelAndCompactActions(t *testing.T) {
	model := (&Envelope{Channel: ChannelConfig, Topic: TopicModelSet}).Marshal(ModelPayload{Model: "openai/gpt"})
	var gotModel ModelPayload
	if err := model.Decode(&gotModel); err != nil {
		t.Fatalf("Decode(model) error = %v", err)
	}
	if gotModel.Model != "openai/gpt" {
		t.Fatalf("model payload = %+v, want openai/gpt", gotModel)
	}

	compact := (&Envelope{Channel: ChannelActions, Topic: TopicCompact}).Marshal(CompactRequestPayload{Reason: "manual"})
	var gotCompact CompactRequestPayload
	if err := compact.Decode(&gotCompact); err != nil {
		t.Fatalf("Decode(compact) error = %v", err)
	}
	if gotCompact.Reason != "manual" {
		t.Fatalf("compact payload = %+v, want manual", gotCompact)
	}
}
