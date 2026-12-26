package openaicompat

import (
	"context"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/param"

	"github.com/bluespada/ox/internal/schema/transport"
)

// GenerateImages sends one image generation request through the OpenAI
// images endpoint.
func (c *Client) GenerateImages(ctx context.Context, req transport.ImageRequest) (transport.ImageResponse, error) {
	if err := c.validate(); err != nil {
		return transport.ImageResponse{}, err
	}
	params := openai.ImageGenerateParams{Prompt: req.Prompt}
	if req.Model != "" {
		params.Model = req.Model
	}
	if req.Size != "" {
		params.Size = openai.ImageGenerateParamsSize(req.Size)
	}
	if req.N > 0 {
		params.N = param.NewOpt(int64(req.N))
	}
	res, err := c.sdk.Images.Generate(ctx, params)
	if err != nil {
		return transport.ImageResponse{}, err
	}
	out := transport.ImageResponse{Images: make([]transport.GeneratedImage, 0, len(res.Data))}
	for _, img := range res.Data {
		out.Images = append(out.Images, transport.GeneratedImage{
			Data:          img.B64JSON,
			MediaType:     imageMediaType(string(res.OutputFormat)),
			URL:           img.URL,
			RevisedPrompt: img.RevisedPrompt,
		})
	}
	return out, nil
}

// imageMediaType maps the response output format to a MIME type, defaulting to
// PNG, the OpenAI images default.
func imageMediaType(format string) string {
	switch strings.ToLower(format) {
	case "jpeg":
		return "image/jpeg"
	case "webp":
		return "image/webp"
	case "gif":
		return "image/gif"
	default:
		return "image/png"
	}
}

// userImageURLs returns the usable source URLs of one message's images.
func userImageURLs(msg *transport.Message) []string {
	urls := make([]string, 0, len(msg.Images))
	for i := range msg.Images {
		if url := msg.Images[i].SourceURL(); url != "" {
			urls = append(urls, url)
		}
	}
	return urls
}
