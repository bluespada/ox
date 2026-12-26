package app

import "github.com/bluespada/ox/internal/config"

// Options are the settings app.Run needs.
type Options struct {
	// NoDaemon forces the in-process app even when settings enable the daemon.
	NoDaemon bool
}

// DaemonEnabled reports whether this run should attach to the daemon. The
// explicit NoDaemon flag overrides the settings daemon.enabled option.
func (o Options) DaemonEnabled(settings *config.Settings) bool {
	return !o.NoDaemon && settings.DaemonEnabled()
}
