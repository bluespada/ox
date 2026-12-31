// Package messages routes transcript rows to their subpackages.
package messages

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/components/messages/notice"
	"github.com/bluespada/ox/internal/tui/components/messages/style"
)

// MarkdownSpeed is the runes per second the opacity window spreads over, so
// the newest runes fade in across DefaultWindow runes of stream time.
const MarkdownSpeed = style.MarkdownSpeed

// gutterWidth is the columns a role gutter takes from the row: the glyph and
// the one-cell gap after it.
const gutterWidth = style.GutterWidth

// Kind selects how one transcript row renders.
type Kind uint8

const (
	// KindUser is a user message.
	KindUser Kind = iota
	// KindAssistant is an assistant message rendered as markdown.
	KindAssistant
	// KindTool is one tool call row.
	KindTool
	// KindReasoning is assistant reasoning rendered as muted markdown.
	KindReasoning
	// KindNotice is a notice row: an abort, a warning, or a status line.
	KindNotice
	// KindCompaction is a compaction summary row.
	KindCompaction
)

// Item is one transcript row.
type Item struct {
	Kind Kind
	Name string
	Text string
	// Args holds a tool row's call arguments as received when the call
	// started; Text holds its result once Finished.
	Args string
	// Running marks a tool row whose call has not finished yet, so its glyph
	// keeps pulsing until the result arrives.
	Running bool
	// Failed marks a tool row whose call ended with an error.
	Failed bool
	// Canceled marks a tool row whose call was canceled rather than failed.
	Canceled bool
	// Calls holds the tool calls of a grouped tool row. Nil for a single call.
	// The pointer is replaced on every update so Item stays comparable for the
	// row memo key.
	Calls *CallGroup
	// DurationMs is how long a finished reasoning row streamed, or a tool
	// call run.
	DurationMs int64
	// Level is the tone of a notice row; ignored by other kinds.
	Level NoticeKind
	// TokensBefore and TokensAfter are the context sizes a compaction row
	// replaced and left behind, shown in its header.
	TokensBefore int64
	TokensAfter  int64
}

// Call is one tool call inside a grouped tool row.
type Call struct {
	Name       string
	Args       string
	Text       string
	Running    bool
	Failed     bool
	Canceled   bool
	DurationMs int64
}

// CallGroup holds the calls one tool row ran. Updates publish a fresh group,
// so an unchanged row keeps the same pointer and re-renders nothing.
type CallGroup struct {
	Calls []Call
}

// NoticeKind is the tone of a notice row.
type NoticeKind = notice.Kind

const (
	NoticeInfo  = notice.Info
	NoticeWarn  = notice.Warn
	NoticeError = notice.Error
)

// Options control how one row renders.
type Options struct {
	// Expanded shows a tool row's raw arguments and result.
	Expanded bool
	// ShowReasoning shows the full reasoning markdown instead of the summary.
	ShowReasoning bool
	// SinceMs is how many milliseconds ago the row last received stream text;
	// only meaningful while Streaming is set.
	SinceMs int64
	// Streaming marks a row still receiving stream text, so it fades in.
	Streaming bool
}

// Render builds one transcript row, or nil for an empty row. The doc is the
// row's reusable markdown renderer, owned by the caller.
func Render(doc *components.Markdown, item Item, colors *uikit.Colors, width int, opt Options) ranch.Element {
	el, _ := renderRow(doc, item, colors, width, opt)
	return el
}
