package openaicompat

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldGenerateImagesFromOpenAIResponse(t *testing.T) {
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/images/generations" {
			t.Errorf("path = %q, want /images/generations", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"created":1,"data":[{"b64_json":"AAAA","revised_prompt":"a cat"}],"output_format":"jpeg"}`))
	}))
	client := New(transport.ClientConfig{
		BaseURL:    server.URL.String(),
		APIKey:     "k",
		HTTPClient: server.HTTPClient,
	})
	res, err := client.GenerateImages(context.Background(), transport.ImageRequest{Prompt: "a cat", Model: "gpt-image-1", N: 1})
	if err != nil {
		t.Fatalf("GenerateImages() error = %v", err)
	}
	if len(res.Images) != 1 {
		t.Fatalf("images = %d, want 1", len(res.Images))
	}
	got := res.Images[0]
	if got.Data != "AAAA" || got.MediaType != "image/jpeg" || got.RevisedPrompt != "a cat" {
		t.Fatalf("image = %+v, want base64 data, image/jpeg, revised prompt", got)
	}
}

func TestShouldSendUserTextAndImageAsCompletionsParts(t *testing.T) {
	msg := &transport.Message{
		Role:   transport.RoleUser,
		Text:   "look",
		Images: []transport.Image{{URL: "https://example.com/a.png"}},
	}
	got, ok := completionsUserMessage(msg)
	if !ok {
		t.Fatal("completionsUserMessage() = not ok, want a user message")
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal error = %v", err)
	}
	text := string(data)
	if !strings.Contains(text, `"look"`) || !strings.Contains(text, `"https://example.com/a.png"`) {
		t.Fatalf("content = %s, want text and image URL", text)
	}
}

func TestShouldSendUserImageAsResponsesInputImage(t *testing.T) {
	msg := &transport.Message{
		Role:   transport.RoleUser,
		Images: []transport.Image{{Data: "AAAA", MediaType: "image/png"}},
	}
	got, ok := responsesUserMessage(msg)
	if !ok {
		t.Fatal("responsesUserMessage() = not ok, want a user message")
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal error = %v", err)
	}
	if !strings.Contains(string(data), `data:image/png;base64,AAAA`) {
		t.Fatalf("content = %s, want the data URL image part", data)
	}
}
