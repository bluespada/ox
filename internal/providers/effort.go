package providers

import "github.com/bluespada/ox/internal/protocol"

// EffortEnabled reports whether effort selects reasoning. Empty, "off", and
// the legacy "none" alias disable it. Unknown levels return
// transport.ErrInvalidEffort.
func EffortEnabled(effort string) (bool, error) {
	return protocol.EffortEnabled(effort)
}
