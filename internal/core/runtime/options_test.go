package runtime

import (
	"bytes"
	"context"
	"reflect"
	"testing"
)

func TestShouldReturnBoundedSandboxDefaultsWhenDefaultOptionsCalled(t *testing.T) {
	got := DefaultOptions()
	want := Options{
		MemoryLimit:      64 << 20,
		MaxStackSize:     1 << 20,
		MaxExecutionTime: 180_000,
		DisableFS:        true,
		DisableClock:     true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DefaultOptions() = %+v, want %+v", got, want)
	}
}

func TestShouldMapEveryRuntimeOptionWhenBuildingQJSOption(t *testing.T) {
	var stdout, stderr bytes.Buffer
	ctx := context.Background()
	options := Options{
		MemoryLimit:        1,
		MaxStackSize:       2,
		MaxExecutionTime:   3,
		GCThreshold:        4,
		DisableBuildCache:  true,
		CacheDir:           "/cache",
		CloseOnContextDone: true,
		Context:            ctx,
		Stdout:             &stdout,
		Stderr:             &stderr,
		CWD:                "/work",
		DisableFS:          true,
		DisableClock:       true,
	}

	got := options.qjsOption()

	if got.MemoryLimit != 1 || got.MaxStackSize != 2 || got.MaxExecutionTime != 3 || got.GCThreshold != 4 {
		t.Errorf("numeric qjs options = %d/%d/%d/%d, want 1/2/3/4", got.MemoryLimit, got.MaxStackSize, got.MaxExecutionTime, got.GCThreshold)
	}
	if !got.DisableBuildCache || got.CacheDir != "/cache" || !got.CloseOnContextDone {
		t.Errorf("cache/context options = %+v, want disabled build cache, cache dir /cache, close on context done", got)
	}
	if got.Context != ctx || got.Stdout != &stdout || got.Stderr != &stderr || got.CWD != "/work" {
		t.Errorf("host options = context %v, stdout %v, stderr %v, cwd %q", got.Context, got.Stdout, got.Stderr, got.CWD)
	}
	if !got.DisableFS || !got.DisableClock {
		t.Errorf("sandbox options = disableFs %v, disableClock %v, want true/true", got.DisableFS, got.DisableClock)
	}
}

func TestShouldFillZeroLimitsWhenApplyingDefaults(t *testing.T) {
	options := Options{}

	got := options.withDefaults()
	if got.MemoryLimit != 64<<20 || got.MaxStackSize != 1<<20 || got.MaxExecutionTime != 180_000 {
		t.Errorf("defaulted limits = %d/%d/%d, want 64MiB/1MiB/180000ms", got.MemoryLimit, got.MaxStackSize, got.MaxExecutionTime)
	}
	if got.DisableFS || got.DisableClock {
		t.Errorf("zero options sandbox = disableFs %v, disableClock %v, want false/false", got.DisableFS, got.DisableClock)
	}
}

func TestShouldNotMutateReceiverWhenApplyingDefaults(t *testing.T) {
	options := Options{}

	_ = options.withDefaults()
	if options.MemoryLimit != 0 || options.MaxStackSize != 0 || options.MaxExecutionTime != 0 {
		t.Fatalf("receiver after defaults = %+v, want unchanged zero limits", options)
	}
}

func TestShouldKeepExplicitLimitsWhenApplyingDefaults(t *testing.T) {
	options := Options{MemoryLimit: 10, MaxStackSize: 20, MaxExecutionTime: 30, DisableFS: true}

	got := options.withDefaults()
	if got.MemoryLimit != 10 || got.MaxStackSize != 20 || got.MaxExecutionTime != 30 || !got.DisableFS {
		t.Errorf("options after defaults = %+v, want 10/20/30 and disableFs true", got)
	}
}
