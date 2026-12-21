package config

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestShouldReturnAbsoluteDefaultShellWhenPlatformDefaultRequested(t *testing.T) {
	got := DefaultShell()
	if !filepath.IsAbs(got) {
		t.Fatalf("DefaultShell() = %q, want absolute path", got)
	}
}

func TestShouldReturnConfiguredShellWhenDefaultShellSet(t *testing.T) {
	settings := &Settings{DefaultShell: "/bin/zsh"}
	if got := settings.Shell(); got != "/bin/zsh" {
		t.Fatalf("Shell() = %q, want /bin/zsh", got)
	}
}

func TestShouldReturnPlatformDefaultWhenSettingsNil(t *testing.T) {
	var settings *Settings
	if got := settings.Shell(); got != DefaultShell() {
		t.Fatalf("Shell() = %q, want %q", got, DefaultShell())
	}
}

func TestShouldRejectRelativeDefaultShellWhenDecodingSettings(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"defaultShell":"bin/sh"}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("DecodeSettings() error = %v, want ErrInvalidSettings", err)
	}
}

func TestShouldAcceptAbsoluteDefaultShellWhenDecodingSettings(t *testing.T) {
	settings, err := DecodeSettings([]byte(`{"defaultShell":"/usr/bin/sh"}`))
	if err != nil {
		t.Fatalf("DecodeSettings() error = %v", err)
	}
	if settings.DefaultShell != "/usr/bin/sh" {
		t.Fatalf("DefaultShell = %q, want /usr/bin/sh", settings.DefaultShell)
	}
}
