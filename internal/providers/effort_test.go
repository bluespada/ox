package providers

import (
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldRejectUnknownEffortWhenCheckingEffortEnabled(t *testing.T) {
	for _, level := range []string{"bogus", "ultra", "none2"} {
		if _, err := EffortEnabled(level); !errors.Is(err, transport.ErrInvalidEffort) {
			t.Errorf("EffortEnabled(%q) error = %v, want ErrInvalidEffort", level, err)
		}
	}
	for _, level := range []string{"", "off", "none"} {
		enabled, err := EffortEnabled(level)
		if err != nil || enabled {
			t.Errorf("EffortEnabled(%q) = %v, %v, want false, nil", level, enabled, err)
		}
	}
}
