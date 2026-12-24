package config

import (
	"errors"
	"testing"
)

func TestShouldDeriveTriggerPercentFromModelWindowWhenUnset(t *testing.T) {
	settings := DefaultCompaction()
	if got := settings.TriggerPercentFor(100_000); got != 85 {
		t.Fatalf("TriggerPercentFor(100000) = %d, want 85 under a 200K window", got)
	}
	if got := settings.TriggerPercentFor(200_000); got != 65 {
		t.Fatalf("TriggerPercentFor(200000) = %d, want 65 at a 200K window", got)
	}
	if got := settings.TriggerPercentFor(1_000_000); got != 65 {
		t.Fatalf("TriggerPercentFor(1000000) = %d, want 65 above a 200K window", got)
	}
}

func TestShouldDisableAutoTriggerWhenModelWindowIsUnknown(t *testing.T) {
	settings := DefaultCompaction()
	if got := settings.TriggerPercentFor(0); got != 0 {
		t.Fatalf("TriggerPercentFor(0) = %d, want 0 when the window is unknown", got)
	}
}

func TestShouldUseConfiguredTriggerPercentWhenSet(t *testing.T) {
	settings := Compaction{TriggerPercent: 40}
	if got := settings.TriggerPercentFor(1_000_000); got != 40 {
		t.Fatalf("TriggerPercentFor(1000000) = %d, want the configured 40", got)
	}
}

func TestShouldDefaultEnabledAndKeepRecentTokensWhenCompactionUnset(t *testing.T) {
	if !(*Compaction)(nil).EnabledValue() {
		t.Fatal("EnabledValue() = false for nil settings, want true")
	}
	if got := (*Compaction)(nil).KeepRecentTokensValue(); got != 20000 {
		t.Fatalf("KeepRecentTokensValue() = %d, want 20000", got)
	}
}

func TestShouldHonorDisabledCompaction(t *testing.T) {
	disabled := false
	settings := Compaction{Enabled: &disabled}
	if settings.EnabledValue() {
		t.Fatal("EnabledValue() = true, want false for enabled:false")
	}
}

func TestShouldRejectOutOfRangeCompactionTriggerPercent(t *testing.T) {
	for _, raw := range []string{`{"compaction":{"triggerPercent":96}}`, `{"compaction":{"triggerPercent":-1}}`} {
		_, err := DecodeSettings([]byte(raw))
		if !errors.Is(err, ErrInvalidSettings) {
			t.Fatalf("DecodeSettings(%s) error = %v, want ErrInvalidSettings", raw, err)
		}
	}
}

func TestShouldRejectMalformedCompactionModelRef(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"compaction":{"model":"anthropic"}}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Errorf("DecodeSettings(model without provider slash) error = %v, want ErrInvalidSettings", err)
	}
	_, err = DecodeSettings([]byte(`{"compaction":{"model":"/thing"}}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Errorf("DecodeSettings(model without provider) error = %v, want ErrInvalidSettings", err)
	}
	_, err = DecodeSettings([]byte(`{"compaction":{"model":"anthropic/"}}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Errorf("DecodeSettings(model without model id) error = %v, want ErrInvalidSettings", err)
	}
}

func TestShouldRejectUnknownCompactionEffortWhenDecodingSettings(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"compaction":{"effort":"ultra"}}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("DecodeSettings(unknown effort) error = %v, want ErrInvalidSettings", err)
	}
}

func TestShouldRejectNegativeCompactionKeepRecentTokens(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"compaction":{"keepRecentTokens":-5}}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("DecodeSettings(negative keepRecentTokens) error = %v, want ErrInvalidSettings", err)
	}
}

func TestShouldAcceptConfiguredCompactionSettings(t *testing.T) {
	settings, err := DecodeSettings([]byte(`{"compaction":{"enabled":false,"triggerPercent":50,"keepRecentTokens":4096,"model":"openai/gpt-5","effort":"high"}}`))
	if err != nil {
		t.Fatalf("DecodeSettings() error = %v", err)
	}
	c := settings.Compaction
	if c == nil || c.Enabled == nil || *c.Enabled || c.TriggerPercent != 50 || c.KeepRecentTokens != 4096 || c.Model != "openai/gpt-5" || c.Effort != "high" {
		t.Fatalf("Compaction = %+v, want false/50/4096/openai/gpt-5/high", c)
	}
}
