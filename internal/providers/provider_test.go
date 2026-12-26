package providers

import (
	"context"
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldResolveProviderForEachWireAPI(t *testing.T) {
	cfg := transport.ClientConfig{BaseURL: "http://127.0.0.1:1", APIKey: "k"}
	for _, wire := range []transport.WireAPI{transport.OpenAIResponses, transport.OpenAICompletions, transport.AnthropicMessages} {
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
	if _, err := NewProvider("unknown", transport.ClientConfig{}); !errors.Is(err, ErrUnknownWireAPI) {
		t.Fatalf("NewProvider error = %v, want ErrUnknownWireAPI", err)
	}
}

func TestShouldReportAnthropicImageGenerationUnsupported(t *testing.T) {
	p, err := NewProvider(transport.AnthropicMessages, transport.ClientConfig{BaseURL: "http://127.0.0.1:1", APIKey: "k"})
	if err != nil {
		t.Fatalf("NewProvider error = %v", err)
	}
	_, err = p.GenerateImages(context.Background(), transport.ImageRequest{Prompt: "a cat"})
	if !errors.Is(err, transport.ErrImageGenerationUnsupported) {
		t.Fatalf("GenerateImages error = %v, want ErrImageGenerationUnsupported", err)
	}
}
