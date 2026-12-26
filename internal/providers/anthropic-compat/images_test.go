package anthropiccompat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldSendUserImageAsAnthropicImageBlock(t *testing.T) {
	blocks := userBlocks(&transport.Message{
		Role:   transport.RoleUser,
		Text:   "look",
		Images: []transport.Image{{URL: "https://example.com/a.png"}},
	})
	if len(blocks) != 2 {
		t.Fatalf("blocks = %d, want text and image", len(blocks))
	}
	data, err := json.Marshal(blocks)
	if err != nil {
		t.Fatalf("marshal error = %v", err)
	}
	if !strings.Contains(string(data), `"type":"text"`) || !strings.Contains(string(data), `"type":"image"`) || !strings.Contains(string(data), `"https://example.com/a.png"`) {
		t.Fatalf("blocks = %s, want a text block and an image URL block", data)
	}
}
