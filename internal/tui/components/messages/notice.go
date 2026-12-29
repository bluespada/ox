package messages

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// NoticeKind selects the tone color of a notice row.
type NoticeKind uint8

const (
	// NoticeInfo is a neutral status line shown dim.
	NoticeInfo NoticeKind = iota
	// NoticeWarn is a caution shown in the warning color.
	NoticeWarn
	// NoticeError is a failure shown in the danger color.
	NoticeError
)

// renderNotice renders one notice row: the text in the tone color, behind a
// blank gutter glyph so it aligns with the other transcript rows. An empty
// text renders no row.
func renderNotice(item Item, colors *uikit.Colors) ranch.Element {
	if item.Text == "" {
		return nil
	}
	color := noticeColor(item.Level, colors)
	return &messageRow{
		prefix:   ranch.Text{Child: " "},
		content:  ranch.Spans{Lines: [][]ranch.Span{{{Text: item.Text, Style: ranch.TextStyle{Color: color}}}}, Wrap: true},
		style:    colors.StreamStyle(),
		finished: true,
	}
}

// noticeColor returns the tone color for a notice kind.
func noticeColor(level NoticeKind, colors *uikit.Colors) ranch.Color {
	switch level {
	case NoticeWarn:
		return colors.Warning
	case NoticeError:
		return colors.Danger
	default:
		return colors.Dim
	}
}
