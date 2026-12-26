package providers

import (
	"context"

	"github.com/bluespada/ox/internal/protocol"
	anthropiccompat "github.com/bluespada/ox/internal/providers/anthropic-compat"
	openaicompat "github.com/bluespada/ox/internal/providers/openai-compat"
)

// ImageGenerator generates images from a prompt.
type ImageGenerator interface {
	GenerateImages(ctx context.Context, req protocol.ImageRequest) (protocol.ImageResponse, error)
}

// Provider is one unified provider over a wire API: the same Stream and image
// generation methods whatever the wire format is.
type Provider struct {
	WireAPI protocol.WireAPI
	stream  StreamFunc
	images  ImageGenerator
}

// NewProvider builds a Provider for wireAPI from cfg.
func NewProvider(wireAPI protocol.WireAPI, cfg protocol.ClientConfig) (*Provider, error) {
	stream, err := Default().Resolve(wireAPI, cfg)
	if err != nil {
		return nil, err
	}
	p := &Provider{WireAPI: wireAPI, stream: stream}
	switch wireAPI {
	case protocol.OpenAIResponses, protocol.OpenAICompletions:
		p.images = openaicompat.New(cfg)
	case protocol.AnthropicMessages:
		p.images = anthropiccompat.New(cfg)
	}
	return p, nil
}

// Stream opens one streaming request for req.
func (p *Provider) Stream(ctx context.Context, req *protocol.Request) (protocol.Stream, error) {
	return p.stream(ctx, req)
}

// GenerateImages generates images from req.
func (p *Provider) GenerateImages(ctx context.Context, req protocol.ImageRequest) (protocol.ImageResponse, error) {
	if p.images == nil {
		return protocol.ImageResponse{}, protocol.ErrImageGenerationUnsupported
	}
	return p.images.GenerateImages(ctx, req)
}
