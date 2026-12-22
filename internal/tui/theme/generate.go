// Package theme generates ox's default TUI theme from the terminal's resolved
// colors: the default foreground and background and the 16 palette entries,
// queried with OSC 10, 11, and 4. The mapping follows opencode's system theme:
// grays derive from the background luminance, muted text is computed from the
// background, and semantic roles map onto the terminal's own ANSI colors, so
// the screen follows whatever terminal theme is active.
package theme

import (
	"math"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components/markdown"
)

// Name is the theme name shown in Options and the footer.
const Name = "default"

// RGB is one resolved 8-bit color.
type RGB struct {
	R, G, B uint8
}

// Terminal holds the terminal colors a theme is generated from. The zero value
// uses the standard ANSI palette with black background and white foreground.
type Terminal struct {
	Background RGB
	Foreground RGB
	Palette    [16]RGB
	HasBG      bool
	HasFG      bool
}

// System is the generated terminal-following theme.
type System struct {
	colors uikit.Colors
}

// New returns a System theme generated from term.
func New(term Terminal) System {
	return System{colors: generate(term)}
}

// Name implements uikit.Theme.
func (System) Name() string { return Name }

// Colors implements uikit.Theme.
func (s System) Colors() uikit.Colors { return s.colors }

// ansiRGB is the fallback palette when the terminal does not answer the
// palette queries, matching xterm's 16 colors.
var ansiRGB = [16]RGB{
	{0x00, 0x00, 0x00}, {0x80, 0x00, 0x00}, {0x00, 0x80, 0x00}, {0x80, 0x80, 0x00},
	{0x00, 0x00, 0x80}, {0x80, 0x00, 0x80}, {0x00, 0x80, 0x80}, {0xc0, 0xc0, 0xc0},
	{0x80, 0x80, 0x80}, {0xff, 0x00, 0x00}, {0x00, 0xff, 0x00}, {0xff, 0xff, 0x00},
	{0x00, 0x00, 0xff}, {0xff, 0x00, 0xff}, {0x00, 0xff, 0xff}, {0xff, 0xff, 0xff},
}

func generate(term Terminal) uikit.Colors {
	palette := term.Palette
	for i := range palette {
		if palette[i] == (RGB{}) {
			palette[i] = ansiRGB[i]
		}
	}
	bg := term.Background
	if !term.HasBG {
		bg = palette[0]
	}
	fg := term.Foreground
	if !term.HasFG {
		fg = palette[7]
	}
	light := luminance(bg) > 127.5
	muted := mutedText(bg, light)
	dim := dimText(bg, muted)

	an := struct {
		red, green, yellow, blue, magenta, cyan, redBright, greenBright RGB
	}{
		red: palette[1], green: palette[2], yellow: palette[3], blue: palette[4],
		magenta: palette[5], cyan: palette[6], redBright: palette[9], greenBright: palette[10],
	}

	toColor := hexColor
	fgColor, mutedColor, dimColor := toColor(fg), toColor(muted), toColor(dim)

	colors := uikit.Colors{
		// Background is the resolved terminal background, used only as the
		// opacity fade target for streaming text. ox never paints a fill:
		// surfaces and diff backgrounds stay transparent.
		Background:   toColor(bg),
		Surface:      ranch.ColorDefault,
		SurfaceAlt:   ranch.ColorDefault,
		Foreground:   fgColor,
		Muted:        mutedColor,
		Accent:       toColor(an.cyan),
		Secondary:    toColor(an.magenta),
		Danger:       toColor(an.red),
		Warning:      toColor(an.yellow),
		Success:      toColor(an.green),
		Info:         toColor(an.cyan),
		Border:       dimColor,
		BorderActive: fgColor,
		BorderSubtle: dimColor,
		GlitchA:      toColor(an.red),
		GlitchB:      toColor(an.greenBright),
		Diff: uikit.DiffColors{
			Added:               toColor(an.green),
			Removed:             toColor(an.red),
			Context:             mutedColor,
			HunkHeader:          mutedColor,
			HighlightAdded:      toColor(an.greenBright),
			HighlightRemoved:    toColor(an.redBright),
			AddedBg:             ranch.ColorDefault,
			RemovedBg:           ranch.ColorDefault,
			ContextBg:           ranch.ColorDefault,
			LineNumber:          mutedColor,
			AddedLineNumberBg:   ranch.ColorDefault,
			RemovedLineNumberBg: ranch.ColorDefault,
		},
		Markdown: markdown.Palette{
			Headings: [6]ranch.Color{
				fgColor, fgColor, fgColor, fgColor, fgColor, fgColor,
			},
			Link:            toColor(an.cyan),
			LinkURL:         toColor(an.blue),
			LinkTitle:       mutedColor,
			Code:            toColor(an.green),
			CodeBlock:       fgColor,
			CodeBG:          ranch.ColorDefault,
			CodeBlockBorder: dimColor,
			Quote:           toColor(an.yellow),
			QuoteBorder:     dimColor,
			Rule:            dimColor,
			ListBullet:      toColor(an.blue),
			TaskChecked:     toColor(an.green),
			TaskUnchecked:   dimColor,
			ListEnumeration: toColor(an.cyan),
			Emph:            toColor(an.yellow),
			Strong:          fgColor,
			Image:           toColor(an.blue),
			ImageText:       toColor(an.cyan),
			Text:            fgColor,
			Muted:           mutedColor,
			Dim:             dimColor,
			Syntax: markdown.SyntaxPalette{
				Comment:     mutedColor,
				Keyword:     toColor(an.magenta),
				Function:    toColor(an.blue),
				Variable:    fgColor,
				String:      toColor(an.green),
				Number:      toColor(an.yellow),
				Type:        toColor(an.cyan),
				Operator:    toColor(an.cyan),
				Punctuation: fgColor,
			},
		},
	}
	return colors
}

func mutedText(bg RGB, light bool) RGB {
	lum := luminance(bg)
	var gray float64
	if light {
		if lum > 245 {
			gray = 75
		} else {
			gray = math.Max(100-(255-lum)*0.2, 60)
		}
	} else {
		if lum < 10 {
			gray = 180
		} else {
			gray = math.Min(160+lum*0.3, 200)
		}
	}
	gray = math.Floor(gray)
	value := uint8(gray)
	return RGB{value, value, value}
}

// dimText returns a neutral gray halfway from the muted text luminance toward
// the background, for borders and rules that should sit quieter than muted text.
func dimText(bg, muted RGB) RGB {
	bgLum := luminance(bg)
	mutedLum := luminance(muted)
	value := uint8(math.Floor(mutedLum + (bgLum-mutedLum)*0.45))
	return RGB{value, value, value}
}

func luminance(c RGB) float64 {
	return 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
}

func hexColor(c RGB) ranch.Color {
	return ranch.ColorHex(hexString(c))
}

func hexString(c RGB) string {
	const digits = "0123456789abcdef"
	out := []byte{'#',
		digits[c.R>>4], digits[c.R&0xf],
		digits[c.G>>4], digits[c.G&0xf],
		digits[c.B>>4], digits[c.B&0xf],
	}
	return string(out)
}
