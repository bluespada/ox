package sessions

import (
	"context"
	"strings"

	"github.com/bluespada/ox/internal/protocol"
)

// A session title is one line, capped at titleMaxWords words and
// titleMaxBytes bytes, so the resume picker lays every row out on one column.
const (
	titleMaxWords = 8
	titleMaxBytes = 120
)

// TitleFromPrompt derives a session title from a prompt: the first non-empty
// line with its whitespace collapsed, capped to the title limits. It returns
// "" when the prompt has no text.
func TitleFromPrompt(text string) string {
	line := ""
	for text != "" {
		candidate, rest, _ := strings.Cut(text, "\n")
		text = rest
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			line = trimmed
			break
		}
	}
	if line == "" {
		return ""
	}
	words := strings.Fields(line)
	if len(words) > titleMaxWords {
		words = words[:titleMaxWords]
	}
	out := words[0]
	if len(out) > titleMaxBytes {
		return clipUTF8(out, titleMaxBytes)
	}
	for _, word := range words[1:] {
		if len(out)+1+len(word) > titleMaxBytes {
			break
		}
		out += " " + word
	}
	return out
}

// adoptTitle records the derived title in memory so Title() matches what
// appendUsageToMeta persisted in the same commit. A session with a stored
// title, including one cleared to empty, keeps it.
func (s *Store) adoptTitle(message *protocol.Message) {
	if s.titled || s.opts.ReadOnly || message == nil || message.Role != protocol.RoleUser {
		return
	}
	title := TitleFromPrompt(message.Text)
	if title == "" {
		return
	}
	s.title = title
	s.titled = true
}

// Title returns the session's stored title, empty when it was cleared or the
// session has no stored title yet.
func (s *Store) Title() string { return s.title }

// SetTitle replaces the session title in the meta doc, so a title written by a
// person or a later title generator survives resume. The title is normalized
// to one capped line; an empty title clears it, which also stops the first
// prompt from naming the session again.
func (s *Store) SetTitle(title string) error {
	title = TitleFromPrompt(title)
	if s.opts.ReadOnly {
		return ErrReadOnly
	}
	err := s.session.Commit(context.Background(), func(tx *Tx) error {
		doc, err := tx.SessionDoc(sessionMetaDefinition, "", nil)
		if err != nil {
			return err
		}
		if doc.Value == nil {
			doc.Value = JSONObject{}
		}
		doc.Value["title"] = title
		return nil
	})
	if err != nil {
		return err
	}
	s.title = title
	s.titled = true
	return nil
}

// clipUTF8 returns the longest prefix of text within maxBytes that ends on a
// rune boundary.
func clipUTF8(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	end := maxBytes
	for end > 0 && text[end]&0xC0 == 0x80 {
		end--
	}
	return text[:end]
}
