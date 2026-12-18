package resolve

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	appDirName       = ".ox"
	settingsFileName = "settings.json"
	modelsFileName   = "models.json"
	sessionsDirName  = "sessions"
)

type Resolver struct {
	home string
}

func New(home string) (Resolver, error) {
	if home == "" {
		resolved, err := os.UserHomeDir()
		if err != nil {
			return Resolver{}, fmt.Errorf("resolve: home directory: %w", err)
		}
		home = resolved
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return Resolver{}, fmt.Errorf("resolve: home directory: %w", err)
	}
	return Resolver{home: abs}, nil
}

func Default() (Resolver, error) { return New("") }

func (r Resolver) HomeDir() string { return r.home }

func (r Resolver) AppDir() string { return filepath.Join(r.home, appDirName) }

func (r Resolver) SettingsFile() string { return filepath.Join(r.AppDir(), settingsFileName) }

func (r Resolver) ModelsFile() string { return filepath.Join(r.AppDir(), modelsFileName) }

func (r Resolver) SessionsDir() string { return filepath.Join(r.AppDir(), sessionsDirName) }

func ProjectAppDir(cwd string) (string, error) {
	if cwd == "" {
		return "", fmt.Errorf("resolve: working directory is required")
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", fmt.Errorf("resolve: project directory: %w", err)
	}
	return filepath.Join(abs, appDirName), nil
}

func ProjectSettingsFile(cwd string) (string, error) {
	dir, err := ProjectAppDir(cwd)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, settingsFileName), nil
}

func ProjectModelsFile(cwd string) (string, error) {
	dir, err := ProjectAppDir(cwd)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, modelsFileName), nil
}
