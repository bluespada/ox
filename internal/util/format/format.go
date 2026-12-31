// Package format renders user-facing amounts, token counts, and elapsed
// durations as short strings.
package format

import (
	"strconv"
	"strings"
	"time"
)

// Money formats a USD amount. Amounts of one dollar or more use two decimals
// and thousands separators ("$1,204.50"); smaller amounts use up to four
// decimals trimmed to at least two ("$0.0114", "$0.50").
func Money(usd float64) string {
	sign := ""
	if usd < 0 {
		sign = "-"
		usd = -usd
	}
	if usd >= 1 {
		whole := int64(usd)
		cents := int64((usd-float64(whole))*100 + 0.5)
		if cents >= 100 {
			whole++
			cents = 0
		}
		return sign + "$" + group(whole) + "." + pad2(cents)
	}
	text := strconv.FormatFloat(usd, 'f', 4, 64)
	text = strings.TrimRight(text, "0")
	if decimals := len(text) - strings.IndexByte(text, '.') - 1; decimals < 2 {
		text = strconv.FormatFloat(usd, 'f', 2, 64)
	}
	return sign + "$" + text
}

func group(n int64) string {
	digits := strconv.FormatInt(n, 10)
	var out strings.Builder
	for i, c := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteRune(c)
	}
	return out.String()
}

func pad2(n int64) string {
	if n < 10 {
		return "0" + strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(n, 10)
}

// Tokens abbreviates a count with K, M, or B: 950, "1.2K", "3.4M", "1.1B".
// Values below one thousand print in full.
func Tokens(n int) string {
	if n < 0 {
		return "-" + Tokens(-n)
	}
	if n < 1000 {
		return strconv.Itoa(n)
	}
	units := []string{"K", "M", "B"}
	value := float64(n)
	unit := 0
	for {
		value /= 1000
		rounded := round1(value)
		if rounded < 1000 || unit == len(units)-1 {
			return trim1(rounded) + units[unit]
		}
		unit++
	}
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}

func trim1(v float64) string {
	text := strconv.FormatFloat(v, 'f', 1, 64)
	return strings.TrimSuffix(text, ".0")
}

// Duration renders compact elapsed time, omitting zero components: "0s", "45s",
// "1m30s", "1h2m3s". Non-positive durations render "0s".
func Duration(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	seconds := int64(d / time.Second)
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	secs := seconds % 60
	var out strings.Builder
	if hours > 0 {
		out.WriteString(strconv.FormatInt(hours, 10) + "h")
	}
	if minutes > 0 {
		out.WriteString(strconv.FormatInt(minutes, 10) + "m")
	}
	if secs > 0 || out.Len() == 0 {
		out.WriteString(strconv.FormatInt(secs, 10) + "s")
	}
	return out.String()
}

// OneLine collapses runs of whitespace (including newlines) into single spaces.
func OneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// ExpandTabs replaces tab characters with three spaces so rendered output aligns.
func ExpandTabs(text string) string {
	return strings.ReplaceAll(text, "\t", "   ")
}
