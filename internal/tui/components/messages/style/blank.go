package style

import "github.com/bluespada/ranch"

// Blank is a one-cell empty gutter placeholder. A plain space text measures
// zero width, so a space prefix makes the row come out one cell short of the
// gutter glyph.
func Blank() ranch.Element {
	return ranch.Box{Style: ranch.BoxStyle{Width: 1}}
}
