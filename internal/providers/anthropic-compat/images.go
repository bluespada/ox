package anthropiccompat

import (
	"context"

	"github.com/bluespada/ox/internal/protocol"
)

// GenerateImages reports that the Anthropic Messages API has no image
// generation endpoint.
func (c *Client) GenerateImages(context.Context, protocol.ImageRequest) (protocol.ImageResponse, error) {
	return protocol.ImageResponse{}, protocol.ErrImageGenerationUnsupported
}
