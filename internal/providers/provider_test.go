package providers

import (
	"context"
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldResolveProviderForEachWireAPI(t *testing.T) {
	cfg := protocol.ClientConfig{BaseURL: "http://127.0.0.1:1", APIKey: "k"}
	for _, wire := range []protocol.WireAPI{protocol.OpenAIResponses, protocol.OpenAICompletions, protocol.AnthropicMessages} {
		p, err := NewProvider(wire, cfg)
		if err != nil {
			t.Fatalf("NewProvider(%q) error = %v", wire, err)
		}
		if p.WireAPI != wire || p.stream == nil || p.images == nil {
			t.Fatalf("NewProvider(%q) = %+v, want wire, stream, and images wired", wire, p)
		}
	}
}

func TestShouldRejectUnknownWireAPIWhenResolvingProvider(t *testing.T) {
	if _, err := NewProvider("unknown", protocol.ClientConfig{}); !errors.Is(err, ErrUnknownWireAPI) {
		t.Fatalf("NewProvider error = %v, want ErrUnknownWireAPI", err)
	}
}

func TestShouldReportAnthropicImageGenerationUnsupported(t *testing.T) {
	p, err := NewProvider(protocol.AnthropicMessages, protocol.ClientConfig{BaseURL: "http://127.0.0.1:1", APIKey: "k"})
	if err != nil {
		t.Fatalf("NewProvider error = %v", err)
	}
	_, err = p.GenerateImages(context.Background(), protocol.ImageRequest{Prompt: "a cat"})
	if !errors.Is(err, protocol.ErrImageGenerationUnsupported) {
		t.Fatalf("GenerateImages error = %v, want ErrImageGenerationUnsupported", err)
	}
}
