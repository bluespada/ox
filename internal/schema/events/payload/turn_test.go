package payload

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestShouldEncodeAgentWhenSetOnTurnEvent(t *testing.T) {
	ev := TurnEvent{Agent: "0193a7b2-0000-7000-8000-000000000001", Seq: 1, Type: "app.text_delta", Text: "hi"}

	data, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("Marshal error: %v", err)
	}
	const want = `{"agent":"0193a7b2-0000-7000-8000-000000000001","seq":1,"type":"app.text_delta","text":"hi"}`
	if got := string(data); got != want {
		t.Errorf("Marshal = %s, want %s", got, want)
	}
}

func TestShouldOmitAgentWhenEmptyOnTurnEvent(t *testing.T) {
	ev := TurnEvent{Seq: 1, Type: "app.turn_end"}

	data, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("Marshal error: %v", err)
	}
	if strings.Contains(string(data), "agent") {
		t.Errorf("Marshal = %s, want no agent key when empty", data)
	}
	const want = `{"seq":1,"type":"app.turn_end"}`
	if got := string(data); got != want {
		t.Errorf("Marshal = %s, want %s", got, want)
	}
}

func TestShouldDecodeLegacyTurnEventWithoutAgent(t *testing.T) {
	var ev TurnEvent
	if err := json.Unmarshal([]byte(`{"seq":1,"type":"app.turn_end"}`), &ev); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}
	if ev.Agent != "" {
		t.Errorf("Agent = %q, want empty for a payload written before the field existed", ev.Agent)
	}
	if ev.Type != "app.turn_end" || ev.Seq != 1 {
		t.Errorf("event = %+v, want type app.turn_end seq 1", ev)
	}
}

func TestShouldRoundTripAgentOnTurnEvent(t *testing.T) {
	want := TurnEvent{Agent: "abc", Seq: 2, Type: "app.text_delta", Text: "x"}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("Marshal error: %v", err)
	}
	var got TurnEvent
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}
	if got.Agent != "abc" || got.Seq != 2 || got.Type != "app.text_delta" || got.Text != "x" {
		t.Errorf("round trip = %+v, want agent abc seq 2 type app.text_delta text x", got)
	}
}
