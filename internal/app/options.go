package app

import "github.com/bluespada/ox/internal/config"

// Options are the settings app.Run needs.
type Options struct {
	// NoDaemon forces the in-process app even when settings enable the daemon.
	NoDaemon bool
	// Resume attaches to an existing agent in the pool instead of creating a
	// new agent for this run.
	Resume bool
	// NoSession keeps the agent's session in memory instead of on disk.
	NoSession bool
	// CWD is the workspace directory; empty uses the current directory.
	CWD string
	// Model and Effort are the CLI selections; empty leaves them blank.
	Model  string
	Effort string
}

// DaemonEnabled reports whether this run should attach to the daemon. The
// explicit NoDaemon flag overrides the settings daemon.enabled option.
func (o Options) DaemonEnabled(settings *config.Settings) bool {
	return !o.NoDaemon && settings.DaemonEnabled()
}
