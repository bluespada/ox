package protocol

import "testing"

func TestShouldFormatProtocolErrorWithCode(t *testing.T) {
	err := ErrorPayload{Code: CodeNotFound, Message: "no such session"}
	if got := err.Error(); got != "not_found: no such session" {
		t.Fatalf("Error() = %q, want code and message", got)
	}
}

func TestShouldRoundTripCWDPayload(t *testing.T) {
	ev := (&Envelope{Channel: ChannelSessions, Topic: TopicCWDChanged}).Marshal(CWDPayload{CWD: "/tmp/a", Revision: 3})
	var got CWDPayload
	if err := ev.Decode(&got); err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if got.CWD != "/tmp/a" || got.Revision != 3 {
		t.Fatalf("payload = %+v, want /tmp/a revision 3", got)
	}
}
