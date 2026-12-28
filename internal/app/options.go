package app

import "github.com/bluespada/ox/internal/config"

// Options are the settings app.Run needs.
type Options struct {
	// NoDaemon forces the in-process app even when settings enable the daemon.
	NoDaemon bool
	// ResumeID resumes an existing session by ID or prefix. Empty starts a
	// new session.
	ResumeID string
	// NoSession keeps the agent's session in memory instead of on disk.
	NoSession bool
	// CWD is the workspace directory; empty uses the current directory.
	CWD string
	// Model and Effort are the initial session selection sent to the server
	// through the SetModel action; empty leaves the configured default.
	Model  string
	Effort string
	// DebugPprof is the loopback port for net/http/pprof; 0 disables it.
	DebugPprof int
	// Models prints the configured models and exits instead of starting the
	// screen.
	Models bool
}

// DaemonEnabled reports whether this run should attach to the daemon. The
// explicit NoDaemon flag overrides the settings daemon.enabled option.
func (o *Options) DaemonEnabled(settings *config.Settings) bool {
	return !o.NoDaemon && settings.DaemonEnabled()
}
