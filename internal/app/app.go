package app

// App holds one ox run.
type App struct {
	state *State
}

// NewApp returns an app with empty state.
func NewApp() *App {
	return &App{state: NewState()}
}
