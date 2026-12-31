package sessions

import (
	"errors"
	"testing"
)

func TestShouldAcceptAbsoluteCWD(t *testing.T) {
	if err := ValidateCWD("/tmp/project"); err != nil {
		t.Fatalf("ValidateCWD(absolute) error = %v, want nil", err)
	}
}

func TestShouldRejectEmptyCWD(t *testing.T) {
	if err := ValidateCWD(""); !errors.Is(err, ErrMissingCWD) {
		t.Fatalf("error = %v, want ErrMissingCWD", err)
	}
	if err := ValidateCWD("   "); !errors.Is(err, ErrMissingCWD) {
		t.Fatalf("error = %v, want ErrMissingCWD", err)
	}
}

func TestShouldRejectRelativeCWD(t *testing.T) {
	if err := ValidateCWD("relative/path"); !errors.Is(err, ErrInvalidCWD) {
		t.Fatalf("error = %v, want ErrInvalidCWD", err)
	}
}
