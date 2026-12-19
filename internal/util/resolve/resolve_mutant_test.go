package resolve

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShouldResolveRelativeHomeToAbsoluteWhenNewCalled(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd error: %v", err)
	}
	r, err := New("relhome")
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	want := filepath.Join(cwd, "relhome", ".ox", "models.json")
	if got := r.ModelsFile(); got != want {
		t.Errorf("ModelsFile = %q, want %q", got, want)
	}
}

func TestShouldResolveRelativeCwdToAbsoluteWhenProjectModelsRequested(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd error: %v", err)
	}
	got, err := ProjectModelsFile("proj")
	if err != nil {
		t.Fatalf("ProjectModelsFile error: %v", err)
	}
	want := filepath.Join(cwd, "proj", ".ox", "models.json")
	if got != want {
		t.Errorf("ProjectModelsFile = %q, want %q", got, want)
	}
}

func TestShouldRejectEmptyCwdWhenResolvingProjectModels(t *testing.T) {
	if _, err := ProjectModelsFile(""); err == nil {
		t.Fatal("ProjectModelsFile error = nil, want error")
	}
}
