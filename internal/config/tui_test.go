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
