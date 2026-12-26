package providers

import (
	"context"
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldReturnStreamFuncWhenWireAPIRegistered(t *testing.T) {
	r := NewRegistry()
	called := 0
	if err := r.Register(protocol.OpenAICompletions, func(protocol.ClientConfig) StreamFunc {
		called++
		return func(context.Context, *protocol.Request) (protocol.Stream, error) { return nil, nil }
	}); err != nil {
		t.Fatalf("Register error: %v", err)
	}

	stream, err := r.Resolve(protocol.OpenAICompletions, protocol.ClientConfig{})
	if err != nil {
		t.Fatalf("Resolve error: %v", err)
	}
	if stream == nil {
		t.Fatal("Resolve stream = nil, want the factory's stream")
	}
	if called != 1 {
		t.Errorf("factory calls = %d, want 1", called)
	}
}

func TestShouldReturnUnknownWireAPIErrorWhenWireAPIUnregistered(t *testing.T) {
	r := NewRegistry()

	if _, err := r.Resolve(protocol.AnthropicMessages, protocol.ClientConfig{}); !errors.Is(err, ErrUnknownWireAPI) {
		t.Errorf("Resolve error = %v, want ErrUnknownWireAPI", err)
	}
}

func TestShouldRejectEmptyWireAPIWhenRegistering(t *testing.T) {
	r := NewRegistry()

	err := r.Register("", func(protocol.ClientConfig) StreamFunc { return nil })
	if !errors.Is(err, ErrInvalidWireAPI) {
		t.Errorf("Register error = %v, want ErrInvalidWireAPI", err)
	}
}

func TestShouldRejectNilFactoryWhenRegistering(t *testing.T) {
	r := NewRegistry()

	if err := r.Register(protocol.OpenAIResponses, nil); !errors.Is(err, ErrNilFactory) {
		t.Errorf("Register error = %v, want ErrNilFactory", err)
	}
}

func TestShouldRejectRegisterOnNilRegistry(t *testing.T) {
	var r *Registry

	err := r.Register(protocol.OpenAIResponses, func(protocol.ClientConfig) StreamFunc { return nil })
	if !errors.Is(err, ErrNilRegistry) {
		t.Errorf("Register error = %v, want ErrNilRegistry", err)
	}
}

func TestShouldResolveEveryBundledWireAPIWhenDefaultRegistryUsed(t *testing.T) {
	for _, wireAPI := range []protocol.WireAPI{
		protocol.OpenAIResponses,
		protocol.OpenAICompletions,
		protocol.AnthropicMessages,
	} {
		stream, err := Default().Resolve(wireAPI, protocol.ClientConfig{})
		if err != nil {
			t.Errorf("Resolve(%q) error = %v", wireAPI, err)
			continue
		}
		if stream == nil {
			t.Errorf("Resolve(%q) stream = nil, want a stream function", wireAPI)
		}
	}
}

func TestShouldReplaceFactoryWhenSameWireAPIRegisteredTwice(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(protocol.OpenAIResponses, func(protocol.ClientConfig) StreamFunc { return nil }); err != nil {
		t.Fatalf("first Register error: %v", err)
	}
	second := func(protocol.ClientConfig) StreamFunc {
		return func(context.Context, *protocol.Request) (protocol.Stream, error) { return nil, nil }
	}

	if err := r.Register(protocol.OpenAIResponses, second); err != nil {
		t.Fatalf("second Register error: %v", err)
	}
	stream, err := r.Resolve(protocol.OpenAIResponses, protocol.ClientConfig{})
	if err != nil {
		t.Fatalf("Resolve error: %v", err)
	}
	if stream == nil {
		t.Error("Resolve stream = nil, want the replacement factory's stream")
	}
}

func TestShouldKeepOtherWireAPIsWhenRegisteringAnother(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(protocol.OpenAIResponses, func(protocol.ClientConfig) StreamFunc {
		return func(context.Context, *protocol.Request) (protocol.Stream, error) { return nil, nil }
	}); err != nil {
		t.Fatalf("Register error: %v", err)
	}

	if _, err := r.Resolve(protocol.AnthropicMessages, protocol.ClientConfig{}); !errors.Is(err, ErrUnknownWireAPI) {
		t.Errorf("Resolve unknown = %v, want ErrUnknownWireAPI", err)
	}
}
