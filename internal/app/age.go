package app

import (
	"strconv"
	"time"
)

// compactAge formats updatedAt relative to now as the picker's age column:
// now, 3m, 2h, or 3d.
func compactAge(updatedAt string, now time.Time) string {
	at, err := time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		return ""
	}
	delta := now.Sub(at)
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
