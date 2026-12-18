package resolve

import (
	"path/filepath"
	"testing"
)

func TestShouldPlaceFilesUnderOxAppDirWhenResolved(t *testing.T) {
	home := t.TempDir()
	r, err := New(home)
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	if got, want := r.SettingsFile(), filepath.Join(home, ".ox", "settings.json"); got != want {
		t.Errorf("SettingsFile = %q, want %q", got, want)
	}
	if got, want := r.ModelsFile(), filepath.Join(home, ".ox", "models.json"); got != want {
		t.Errorf("ModelsFile = %q, want %q", got, want)
	}
	if got, want := r.SessionsDir(), filepath.Join(home, ".ox", "sessions"); got != want {
		t.Errorf("SessionsDir = %q, want %q", got, want)
	}
}

func TestShouldPlaceProjectFilesUnderOxDirWhenCwdGiven(t *testing.T) {
	cwd := t.TempDir()
	settings, err := ProjectSettingsFile(cwd)
	if err != nil {
		t.Fatalf("ProjectSettingsFile error: %v", err)
	}
	models, err := ProjectModelsFile(cwd)
	if err != nil {
		t.Fatalf("ProjectModelsFile error: %v", err)
	}
	if want := filepath.Join(cwd, ".ox", "settings.json"); settings != want {
		t.Errorf("ProjectSettingsFile = %q, want %q", settings, want)
	}
	if want := filepath.Join(cwd, ".ox", "models.json"); models != want {
		t.Errorf("ProjectModelsFile = %q, want %q", models, want)
	}
}

func TestShouldRejectEmptyCwdWhenResolvingProjectFiles(t *testing.T) {
	if _, err := ProjectSettingsFile(""); err == nil {
		t.Fatal("ProjectSettingsFile error = nil, want error")
	}
}
