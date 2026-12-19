package app

import (
	"bytes"
	"testing"

	"github.com/bluespada/ox/internal/config"
)

func boolPtr(value bool) *bool { return &value }

func TestShouldUseSandboxedRuntimeDefaultsWhenNoRuntimeSettings(t *testing.T) {
	var out, errOut bytes.Buffer
	a := &App{
		cwd:      "/work",
		out:      &out,
		errOut:   &errOut,
		snapshot: &config.Snapshot{Settings: &config.Settings{}},
	}

	got := a.runtimeOptions()
	if got.MemoryLimit != 64<<20 || got.MaxStackSize != 1<<20 || got.MaxExecutionTime != 180_000 {
		t.Errorf("limits = %d/%d/%d, want 64MiB/1MiB/180000ms", got.MemoryLimit, got.MaxStackSize, got.MaxExecutionTime)
	}
	if !got.DisableFS || !got.DisableClock {
		t.Errorf("sandbox = disableFs %v, disableClock %v, want true/true", got.DisableFS, got.DisableClock)
	}
	if got.CWD != "/work" || got.Stdout != &out || got.Stderr != &errOut {
		t.Errorf("host options = cwd %q, stdout %v, stderr %v", got.CWD, got.Stdout, got.Stderr)
	}
}

func TestShouldOverrideRuntimeOptionsWhenRuntimeSettingsSet(t *testing.T) {
	var out, errOut bytes.Buffer
	a := &App{
		cwd:    "/work",
		out:    &out,
		errOut: &errOut,
		snapshot: &config.Snapshot{Settings: &config.Settings{Runtime: &config.Runtime{
			MemoryLimit:        1024,
			MaxStackSize:       2048,
			MaxExecutionTime:   3000,
			GCThreshold:        4096,
			DisableBuildCache:  true,
			CloseOnContextDone: true,
			CacheDir:           "/cache",
			Sandbox: &config.Sandbox{
				DisableFS:   boolPtr(false),
				DisableTime: boolPtr(false),
			},
		}}},
	}

	got := a.runtimeOptions()
	if got.MemoryLimit != 1024 || got.MaxStackSize != 2048 || got.MaxExecutionTime != 3000 || got.GCThreshold != 4096 {
		t.Errorf("limits = %d/%d/%d/%d, want 1024/2048/3000/4096", got.MemoryLimit, got.MaxStackSize, got.MaxExecutionTime, got.GCThreshold)
	}
	if !got.DisableBuildCache || !got.CloseOnContextDone || got.CacheDir != "/cache" {
		t.Errorf("flags/cache = %v/%v/%q, want true/true//cache", got.DisableBuildCache, got.CloseOnContextDone, got.CacheDir)
	}
	if got.DisableFS || got.DisableClock {
		t.Errorf("sandbox = disableFs %v, disableClock %v, want false/false", got.DisableFS, got.DisableClock)
	}
}

func TestShouldKeepSandboxDefaultsWhenRuntimeSettingsOmitSandbox(t *testing.T) {
	a := &App{
		snapshot: &config.Snapshot{Settings: &config.Settings{Runtime: &config.Runtime{
			MemoryLimit: 1024,
		}}},
	}

	got := a.runtimeOptions()
	if got.MemoryLimit != 1024 {
		t.Errorf("MemoryLimit = %d, want 1024", got.MemoryLimit)
	}
	if !got.DisableFS || !got.DisableClock {
		t.Errorf("sandbox = disableFs %v, disableClock %v, want true/true", got.DisableFS, got.DisableClock)
	}
}
