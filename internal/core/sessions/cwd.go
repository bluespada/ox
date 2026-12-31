package sessions

import (
	"errors"
	"path/filepath"
	"strings"
)

var (
	// ErrMissingCWD reports a fresh session request that carried no working
	// directory. The daemon never picks one.
	ErrMissingCWD = errors.New("sessions: new session needs a cwd")
	// ErrInvalidCWD reports a working directory that is not an absolute path.
	ErrInvalidCWD = errors.New("sessions: cwd must be an absolute path")
)

// ValidateCWD checks the client's working directory for a fresh session.
func ValidateCWD(cwd string) error {
	if strings.TrimSpace(cwd) == "" {
		return ErrMissingCWD
	}
	if !filepath.IsAbs(cwd) {
		return ErrInvalidCWD
	}
	return nil
}
