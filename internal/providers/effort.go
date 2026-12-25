package providers

import "github.com/bluespada/ox/internal/schema/transport"

// EffortEnabled reports whether effort selects reasoning. Empty, "off", and
// the legacy "none" alias disable it. Unknown levels return
// transport.ErrInvalidEffort.
func EffortEnabled(effort string) (bool, error) {
	return transport.EffortEnabled(effort)
}
