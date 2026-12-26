package tui

import (
	"testing"

	"github.com/bluespada/ranch"
)

func TestShouldDisableMouseInInlineModeOnly(t *testing.T) {
	inline := renderOptions(false)
	if !inline.DisableMouse || inline.ScreenMode != ranch.InlineRenderer {
		t.Fatalf("inline options = %+v, want inline with mouse disabled", inline)
	}
	alt := renderOptions(true)
	if alt.DisableMouse || alt.ScreenMode != ranch.AltRenderer {
		t.Fatalf("alt options = %+v, want alt screen with mouse enabled", alt)
	}
}
