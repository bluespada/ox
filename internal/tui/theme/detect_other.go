//go:build !unix

package theme

import "os"

// Detect returns the standard ANSI theme on platforms without the terminal
// color probe.
func Detect(_, _ *os.File) System {
	return New(Terminal{})
}
