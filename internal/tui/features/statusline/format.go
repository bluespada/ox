package statusline

import (
	"math"
	"strconv"
	"strings"

	"github.com/bluespada/ox/internal/tui/state"
)

// pi's footer figure formats, adapted to Go: tokens compact to three
// significant digits with at most one fraction ("980", "9.3K", "128K",
// "1.1M"), a share as whole percent ("99%", "100%"), and cost as
// "<$1", whole dollars ("$12"), or compact kilodollars ("$1.2K").

// tokensLabel formats a token count the way pi's compact token format does.
func tokensLabel(tokens int) string {
	if tokens < 1000 {
		return strconv.Itoa(tokens)
	}
	return compact(float64(tokens), "", "K", "M", "B", "T")
}

// costFigure formats the conversation's spend as "<$1", "$12", or "$1.2K".
// It returns "" until a response reports a non-zero cost.
func costFigure(status state.Status) string {
	if status.Usage == nil || status.Usage.Cost == nil || status.Usage.Cost.Total <= 0 {
		return ""
	}
	amount := status.Usage.Cost.Total
	if amount < 1 {
		return "<$1"
	}
	if amount < 1000 {
		return "$" + strconv.FormatFloat(math.Round(amount), 'f', 0, 64)
	}
	return compact(amount, "$", "K", "M", "B", "T")
}

// compact scales value by thousands until it fits, keeping three significant
// digits and at most one fraction digit, the roundings pi's Intl compact
// format uses. A scale that would round to 1000 promotes to the next unit.
func compact(value float64, prefix, k, m, b, t string) string {
	units := []string{"", k, m, b, t}
	index := 0
	for index < len(units)-1 && value >= 1000 {
		value /= 1000
		index++
	}
	digits := 0
	if value >= 100 {
		digits = 0
	} else if value >= 10 {
		digits = 1
	} else {
		digits = 1
	}
	rounded := roundHalfUp(value, digits)
	if rounded >= 1000 && index < len(units)-1 {
		value /= 1000
		index++
		digits = 0
		rounded = roundHalfUp(value, digits)
	}
	number := strconv.FormatFloat(rounded, 'f', digits, 64)
	number = strings.TrimSuffix(number, ".0")
	return prefix + number + units[index]
}

// roundHalfUp rounds to digits decimals, ties away from zero, the rounding
// Intl's default halfExpand uses rather than Go's half-to-even.
func roundHalfUp(value float64, digits int) float64 {
	scale := math.Pow10(digits)
	return math.Floor(value*scale+0.5) / scale
}

// percentLabel formats a share (0 to 1) as whole percent, rounding to nearest
// with ties away from zero: 0.996 is "100%".
func percentLabel(share float64) string {
	return strconv.Itoa(int(math.Floor(share*100+0.5))) + "%"
}
