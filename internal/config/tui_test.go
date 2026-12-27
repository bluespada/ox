package config

import "testing"

func TestShouldDecodeFullScreenModeWhenSet(t *testing.T) {
	s, err := DecodeSettings([]byte(`{"defaultModel":"openai/gpt-5","fullScreenMode":true}`))
	if err != nil {
		t.Fatalf("DecodeSettings error: %v", err)
	}
	if !s.FullScreenMode {
		t.Error("FullScreenMode = false, want true")
	}
	if !s.FullScreen() {
		t.Error("FullScreen() = false, want true")
	}
}

func TestShouldDrawInlineWhenFullScreenModeOmitted(t *testing.T) {
	s, err := DecodeSettings([]byte(`{"defaultModel":"openai/gpt-5"}`))
	if err != nil {
		t.Fatalf("DecodeSettings error: %v", err)
	}
	if s.FullScreenMode {
		t.Error("FullScreenMode = true, want false")
	}
	if s.FullScreen() {
		t.Error("FullScreen() = true, want false")
	}
	var nilSettings *Settings
	if nilSettings.FullScreen() {
		t.Error("nil Settings FullScreen() = true, want false")
	}
}

func TestShouldDecodeVisualStyleAndThemeWhenSet(t *testing.T) {
	s, err := DecodeSettings([]byte(`{"defaultModel":"openai/gpt-5","visualStyle":"zen","themes":"dracula"}`))
	if err != nil {
		t.Fatalf("DecodeSettings error: %v", err)
	}
	if got := s.VisualStyle; got != VisualStyleZen {
		t.Errorf("VisualStyle = %q, want %q", got, VisualStyleZen)
	}
	if got := s.Style(); got != VisualStyleZen {
		t.Errorf("Style() = %q, want %q", got, VisualStyleZen)
	}
	if got := s.Theme(); got != "dracula" {
		t.Errorf("Theme() = %q, want %q", got, "dracula")
	}
}

func TestShouldDefaultVisualStyleAndThemeWhenOmitted(t *testing.T) {
	s, err := DecodeSettings([]byte(`{"defaultModel":"openai/gpt-5"}`))
	if err != nil {
		t.Fatalf("DecodeSettings error: %v", err)
	}
	if got := s.Style(); got != VisualStyleDefault {
		t.Errorf("Style() = %q, want %q", got, VisualStyleDefault)
	}
	if got := s.Theme(); got != "" {
		t.Errorf("Theme() = %q, want empty", got)
	}
	var nilSettings *Settings
	if got := nilSettings.Style(); got != VisualStyleDefault {
		t.Errorf("nil Style() = %q, want %q", got, VisualStyleDefault)
	}
	if got := nilSettings.Theme(); got != "" {
		t.Errorf("nil Theme() = %q, want empty", got)
	}
}

func TestShouldRejectUnknownVisualStyle(t *testing.T) {
	if _, err := DecodeSettings([]byte(`{"defaultModel":"openai/gpt-5","visualStyle":"fancy"}`)); err == nil {
		t.Fatal("DecodeSettings accepted visualStyle fancy, want an error")
	}
}
