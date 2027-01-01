package mcp

import (
	"errors"
	"net/http"
	"testing"
)

func TestShouldMarkFailedWhenErrorIsPlain403(t *testing.T) {
	if got := statusForErr(httpStatusError{status: http.StatusForbidden}); got != StatusFailed {
		t.Fatalf("status = %q, want %q", got, StatusFailed)
	}
}

func TestShouldMarkFailedWhenErrorTextMentions403(t *testing.T) {
	if got := statusForErr(errors.New("rejected by transport: http 403")); got != StatusFailed {
		t.Fatalf("status = %q, want %q", got, StatusFailed)
	}
}

func TestShouldMarkNeedsAuthWhenErrorTextIs401(t *testing.T) {
	if got := statusForErr(errors.New("rejected by transport: http 401")); got != StatusNeedsAuth {
		t.Fatalf("status = %q, want %q", got, StatusNeedsAuth)
	}
}

func TestShouldMarkFailedWhenErrorIsOtherStatus(t *testing.T) {
	if got := statusForErr(httpStatusError{status: http.StatusBadGateway}); got != StatusFailed {
		t.Fatalf("status = %q, want %q", got, StatusFailed)
	}
}

func BenchmarkStatusForErr(b *testing.B) {
	err := errors.New("rejected by transport: http 403")
	for i := 0; i < b.N; i++ {
		_ = statusForErr(err)
	}
}
