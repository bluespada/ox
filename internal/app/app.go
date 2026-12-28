package app

// App holds one ox run.
type App struct {
	state *State
	opts  Options
}

// NewApp returns an app with empty state.
func NewApp(opts *Options) *App {
	return &App{state: NewState(), opts: *opts}
}
