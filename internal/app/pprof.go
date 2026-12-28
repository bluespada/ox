package app

import (
	"strconv"

	"github.com/bluespada/ox/internal/pprof"
)

// startPprof serves net/http/pprof on the loopback port when port is non-zero
// and returns the function that shuts it down. A zero port is a no-op.
func startPprof(port int) (func(), error) {
	if port == 0 {
		return func() {}, nil
	}
	return pprof.Start(port)
}

// daemonPprofArgs returns the flag that carries port to a spawned daemon serve
// child, or nil when pprof is disabled. The equals form is required: the flag
// is optional-value, so a space-separated port reads as a positional argument.
func daemonPprofArgs(port int) []string {
	if port == 0 {
		return nil
	}
	return []string{"--debug-pprof=" + strconv.Itoa(port)}
}
