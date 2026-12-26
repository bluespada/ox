package anthropiccompat

import (
	"context"

	"github.com/bluespada/ox/internal/schema/transport"
)

// GenerateImages reports that the Anthropic Messages API has no image
// generation endpoint.
func (c *Client) GenerateImages(context.Context, transport.ImageRequest) (transport.ImageResponse, error) {
	return transport.ImageResponse{}, transport.ErrImageGenerationUnsupported
}
