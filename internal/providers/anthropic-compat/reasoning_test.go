package anthropiccompat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	eventkeys "github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldReplayMultipleThinkingBlocksInOrder(t *testing.T) {
	var gotBody []byte
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
	}))
	defer server.Close()
	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &transport.Request{
		Model: transport.Model{ID: "claude-x", Reasoning: true, MaxOutput: 8000},
		Messages: []transport.Message{
			{Role: transport.RoleUser, Text: "hi"},
			{Role: transport.RoleAssistant, ReasoningBlocks: []transport.ReasoningBlock{
				{Text: "first", Signature: "sig1"},
				{Redacted: true, Data: "opaque"},
				{Text: "last", Signature: "sig2"},
			}, Text: "done"},
		},
		Effort: "medium",
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	_ = stream.Close()
	var body struct {
		Messages []struct {
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(gotBody, &body); err != nil {
		t.Fatalf("unmarshal body: %v", err)
	}
	assistant := body.Messages[1].Content
	if len(assistant) != 4 {
		t.Fatalf("assistant blocks = %d, want 4: %+v", len(assistant), assistant)
	}
	wantTypes := []string{"thinking", "redacted_thinking", "thinking", "text"}
	for i, want := range wantTypes {
		if assistant[i]["type"] != want {
			t.Errorf("block %d type = %v, want %s", i, assistant[i]["type"], want)
		}
	}
	if assistant[1]["data"] != "opaque" {
		t.Errorf("redacted block data = %v, want opaque", assistant[1]["data"])
	}
}

func TestShouldOmitThinkingReplayWhenEffortIsOff(t *testing.T) {
	var gotBody []byte
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
	}))
	defer server.Close()
	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &transport.Request{
		Model: transport.Model{ID: "claude-x", Reasoning: true},
		Messages: []transport.Message{
			{Role: transport.RoleUser, Text: "hi"},
			{Role: transport.RoleAssistant, ReasoningBlocks: []transport.ReasoningBlock{{Text: "first", Signature: "sig1"}}, Text: "done"},
		},
		Effort: "off",
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	_ = stream.Close()
	if got := string(gotBody); contains(got, "thinking") {
		t.Errorf("body contains thinking when effort off: %s", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestShouldSendOutputConfigEffortForAnthropic(t *testing.T) {
	for _, level := range []string{"low", "medium", "high", "xhigh", "max"} {
		var gotBody []byte
		server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotBody, _ = io.ReadAll(r.Body)
		}))
		stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &transport.Request{
			Model:    transport.Model{ID: "claude-x", Reasoning: true},
			Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
			Effort:   level,
		})
		if err != nil {
			server.Close()
			t.Fatalf("%s: StreamMessages error: %v", level, err)
		}
		_ = stream.Close()
		server.Close()
		var body struct {
			Thinking     map[string]any `json:"thinking"`
			OutputConfig struct {
				Effort string `json:"effort"`
			} `json:"output_config"`
		}
		if err := json.Unmarshal(gotBody, &body); err != nil {
			t.Fatalf("%s: unmarshal body: %v", level, err)
		}
		if body.OutputConfig.Effort != level {
			t.Errorf("%s: output_config.effort = %q, want %s", level, body.OutputConfig.Effort, level)
		}
		if body.Thinking["type"] != "adaptive" {
			t.Errorf("%s: thinking.type = %v, want adaptive", level, body.Thinking["type"])
		}
	}
}

func TestShouldKeepLegacyThinkingFieldsWhenStreamSendsOneBlock(t *testing.T) {
	server := sseServer(t, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"model\":\"claude-x\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\nevent: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\",\"thinking\":\"\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"Hmm\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"sig-1\"}}\n\nevent: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	defer server.Close()
	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "claude-x", Reasoning: true},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
		Effort:   "high",
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	events := collectEvents(t, stream)
	done := events[len(events)-1]
	if done.Message == nil || done.Message.Reasoning != "Hmm" || done.Message.ReasoningSignature != "sig-1" {
		t.Fatalf("message reasoning = %+v", done.Message)
	}
	if len(done.Message.ReasoningBlocks) != 1 || done.Message.ReasoningBlocks[0].Text != "Hmm" || done.Message.ReasoningBlocks[0].Signature != "sig-1" {
		t.Errorf("ReasoningBlocks = %+v, want one Hmm/sig-1", done.Message.ReasoningBlocks)
	}
	_ = eventkeys.EventDone
}
