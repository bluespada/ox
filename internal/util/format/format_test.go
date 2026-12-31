package format

import (
	"testing"
	"time"
)

func TestShouldFormatUsdAmountsWhenMoneyCalled(t *testing.T) {
	cases := []struct {
		name string
		in   float64
		want string
	}{
		{"zero", 0, "$0.00"},
		{"half dollar", 0.5, "$0.50"},
		{"sub-cent", 0.0114, "$0.0114"},
		{"sub-cent trims trailing zero", 0.011, "$0.011"},
		{"one dollar", 1, "$1.00"},
		{"dollars and cents", 12.35, "$12.35"},
		{"thousands separator", 1204.5, "$1,204.50"},
		{"millions separator", 1000000, "$1,000,000.00"},
		{"negative", -2.5, "-$2.50"},
		{"rounds cents up", 1.999, "$2.00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Money(tc.in); got != tc.want {
				t.Errorf("Money(%v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestShouldAbbreviateTokenCountsWhenTokensCalled(t *testing.T) {
	cases := []struct {
		name string
		in   int
		want string
	}{
		{"small", 950, "950"},
		{"zero", 0, "0"},
		{"boundary", 999, "999"},
		{"one thousand", 1000, "1K"},
		{"kilobytes", 1200, "1.2K"},
		{"rounds up across unit", 999999, "1M"},
		{"millions", 3400000, "3.4M"},
		{"billions", 1100000000, "1.1B"},
		{"no trailing zero", 2000, "2K"},
		{"negative", -1500, "-1.5K"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Tokens(tc.in); got != tc.want {
				t.Errorf("Tokens(%d) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestShouldFormatCompactElapsedTimeWhenDurationCalled(t *testing.T) {
	cases := []struct {
		name string
		in   time.Duration
		want string
	}{
		{"zero", 0, "0s"},
		{"negative", -5 * time.Second, "0s"},
		{"seconds", 45 * time.Second, "45s"},
		{"sub-second floors", 900 * time.Millisecond, "0s"},
		{"minutes and seconds", 90 * time.Second, "1m30s"},
		{"whole minute", time.Minute, "1m"},
		{"whole hour", time.Hour, "1h"},
		{"hours minutes seconds", time.Hour + 2*time.Minute + 3*time.Second, "1h2m3s"},
		{"skips empty minutes", time.Hour + 3*time.Second, "1h3s"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Duration(tc.in); got != tc.want {
				t.Errorf("Duration(%v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestShouldCollapseWhitespaceWhenOneLineCalled(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"single line", "hello world", "hello world"},
		{"multiline and tabs", "  hello\n\t world  \nfoo ", "hello world foo"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := OneLine(tc.in); got != tc.want {
				t.Errorf("OneLine(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestShouldReplaceTabsWithThreeSpacesWhenExpandTabsCalled(t *testing.T) {
	if got := ExpandTabs("a\tb\tc"); got != "a   b   c" {
		t.Errorf("ExpandTabs() = %q, want %q", got, "a   b   c")
	}
	if got := ExpandTabs("no tabs"); got != "no tabs" {
		t.Errorf("ExpandTabs() = %q, want %q", got, "no tabs")
	}
}
