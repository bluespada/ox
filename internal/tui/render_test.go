package tui

import (
	"testing"

	"github.com/bluespada/ranch"
)

func TestShouldDisableMouseInInlineModeOnly(t *testing.T) {
	t.Setenv("OX_DEBUG", "")
	inline := renderOptions(false)
	if !inline.DisableMouse || inline.ScreenMode != ranch.InlineRenderer || inline.Debug {
		t.Fatalf("inline options = %+v, want inline with mouse disabled and debug off", inline)
	}
	alt := renderOptions(true)
	if alt.DisableMouse || alt.ScreenMode != ranch.AltRenderer || alt.Debug {
		t.Fatalf("alt options = %+v, want alt screen with mouse enabled and debug off", alt)
	}
}

func TestShouldEnableDebugWhenOXDebugSet(t *testing.T) {
	t.Setenv("OX_DEBUG", "1")
	if got := renderOptions(false); !got.Debug {
		t.Fatalf("inline options = %+v, want debug on with OX_DEBUG=1", got)
	}
	if got := renderOptions(true); !got.Debug {
		t.Fatalf("alt options = %+v, want debug on with OX_DEBUG=1", got)
	}
}
