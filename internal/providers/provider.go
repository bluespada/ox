package providers

import (
	"context"

	anthropiccompat "github.com/bluespada/ox/internal/providers/anthropic-compat"
	openaicompat "github.com/bluespada/ox/internal/providers/openai-compat"
	"github.com/bluespada/ox/internal/schema/transport"
)

// ImageGenerator generates images from a prompt.
type ImageGenerator interface {
	GenerateImages(ctx context.Context, req transport.ImageRequest) (transport.ImageResponse, error)
}

// Provider is one unified provider over a wire API: the same Stream and image
// generation methods whatever the wire format is.
type Provider struct {
	WireAPI transport.WireAPI
	stream  StreamFunc
	images  ImageGenerator
}

// NewProvider builds a Provider for wireAPI from cfg.
func NewProvider(wireAPI transport.WireAPI, cfg transport.ClientConfig) (*Provider, error) {
	stream, err := Default().Resolve(wireAPI, cfg)
	if err != nil {
		return nil, err
	}
	p := &Provider{WireAPI: wireAPI, stream: stream}
	switch wireAPI {
	case transport.OpenAIResponses, transport.OpenAICompletions:
		p.images = openaicompat.New(cfg)
	case transport.AnthropicMessages:
		p.images = anthropiccompat.New(cfg)
	}
	return p, nil
}

// Stream opens one streaming request for req.
func (p *Provider) Stream(ctx context.Context, req *transport.Request) (transport.Stream, error) {
	return p.stream(ctx, req)
}

// GenerateImages generates images from req.
func (p *Provider) GenerateImages(ctx context.Context, req transport.ImageRequest) (transport.ImageResponse, error) {
	if p.images == nil {
		return transport.ImageResponse{}, transport.ErrImageGenerationUnsupported
	}
	return p.images.GenerateImages(ctx, req)
}
