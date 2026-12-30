package sessions

import (
	"testing"
	"time"
)

func TestShouldRenderCompactAgeBuckets(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		updatedAt string
		want      string
	}{
		{"just now", now.Add(-20 * time.Second).Format(time.RFC3339Nano), "now"},
		{"minutes", now.Add(-5 * time.Minute).Format(time.RFC3339Nano), "5m"},
		{"hours", now.Add(-2 * time.Hour).Format(time.RFC3339Nano), "2h"},
		{"days", now.Add(-72 * time.Hour).Format(time.RFC3339Nano), "3d"},
		{"future", now.Add(5 * time.Minute).Format(time.RFC3339Nano), "now"},
		{"empty", "", ""},
		{"garbage", "not-a-time", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Age(tc.updatedAt, now); got != tc.want {
				t.Fatalf("Age(%q) = %q, want %q", tc.updatedAt, got, tc.want)
			}
		})
	}
}
