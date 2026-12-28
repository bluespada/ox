// Package messages renders the transcript row kinds: user and assistant
// messages, reasoning summaries, and tool calls.
package messages

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

// MarkdownSpeed is the runes per second the opacity window spreads over, so
// the newest runes fade in across DefaultWindow runes of stream time.
const MarkdownSpeed = 120

// gutterWidth is the columns a role gutter takes from the row: the glyph and
// the one-cell gap after it.
const gutterWidth = 2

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
	// DurationMs is how long a finished reasoning row streamed, shown in the
	// collapsed "Thought for Ns" summary.
	DurationMs int64
}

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
	switch item.Kind {
	case KindAssistant:
		return renderAssistant(doc, item, colors, width, opt.SinceMs, opt.Streaming)
	case KindReasoning:
		return renderReasoning(doc, item, colors, width, opt.SinceMs, opt.Streaming, opt.ShowReasoning)
	case KindTool:
		return renderTool(item, colors, opt.Expanded)
	case KindUser:
		return renderUser(doc, item, colors, width)
	default:
		return nil
	}
}

// assistantGutter is the dim bullet drawn in front of an assistant row, the
// same agent gutter the kit's codex example uses.
func assistantGutter(colors *uikit.Colors) ranch.Element {
	return ranch.Text{Style: ranch.TextStyle{Color: colors.Foreground, Dim: true}, Child: "•"}
}

// renderUser renders a user row through the row's markdown renderer so the
// prompt text keeps markdown formatting. A heavy bar on the left spans every
// line the markdown wraps to, so the prompt reads as one block.
func renderUser(doc *components.Markdown, item Item, colors *uikit.Colors, width int) ranch.Element {
	if item.Text == "" {
		return nil
	}
	style := colors.MarkdownStyle()
	doc.Style = style
	doc.Content = item.Text
	content := highlightSigils(doc.Static(max(width-gutterWidth, 1)), style.Palette.Text, colors.Accent)
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:    ranch.StyleFlexCol,
			Border:  ranch.BorderStyleCustom{Left: true, Vertical: '┃'},
			Color:   colors.Accent,
			Padding: ranch.Padding{Left: 1},
		},
		Children: []ranch.Element{content},
	}
}

// renderAssistant renders an assistant row through the row's markdown renderer
// behind the agent bullet. A freshly streamed row fades its newest runes in
// with the opacity effect; once the settle window passes Live returns the still
// document.
func renderAssistant(doc *components.Markdown, item Item, colors *uikit.Colors, width int, sinceMs int64, streaming bool) ranch.Element {
	if item.Text == "" {
		return nil
	}
	style := colors.MarkdownStyle()
	doc.Style = style
	doc.Effect = components.Opacity
	doc.Content = item.Text
	inner := max(width-gutterWidth, 1)
	var content ranch.Element
	if streaming {
		content = doc.Live(inner, int(sinceMs), MarkdownSpeed)
	} else {
		content = doc.Static(inner)
	}
	return components.MessageContent{
		PrefixStyle: components.PrefixShimmerWave,
		Prefix:      assistantGutter(colors),
		Content:     highlightSigils(content, style.Palette.Text, colors.Accent),
		Style:       colors.StreamStyle(),
		Finished:    !streaming,
	}
}
