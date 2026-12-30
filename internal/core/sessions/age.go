package sessions

import (
	"strconv"
	"time"
)

// Age renders how long ago updatedAt was, compact for a single-line picker
// row: "now", "5m", "2h", or "3d". A missing or unparsable timestamp renders
// "".
func Age(updatedAt string, now time.Time) string {
	at, err := parseTimestamp(updatedAt)
	if err != nil {
		return ""
	}
	delta := max(now.Sub(at), 0)
	switch {
	case delta < time.Minute:
		return "now"
	case delta < time.Hour:
		return strconv.Itoa(int(delta/time.Minute)) + "m"
	case delta < 24*time.Hour:
		return strconv.Itoa(int(delta/time.Hour)) + "h"
	default:
		return strconv.Itoa(int(delta/(24*time.Hour))) + "d"
	}
}
