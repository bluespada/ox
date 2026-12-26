package config

import "testing"

func TestShouldDefaultDaemonToEnabledIPCAndDefaultPort(t *testing.T) {
	s, err := DecodeSettings([]byte(`{"defaultModel":"openai/gpt-5"}`))
	if err != nil {
		t.Fatalf("DecodeSettings error: %v", err)
	}
	if !s.DaemonEnabled() {
		t.Error("DaemonEnabled() = false, want true by default")
	}
	if got := s.Daemon.Mode(); got != DaemonIPC {
		t.Errorf("Daemon.Mode() = %q, want %q", got, DaemonIPC)
	}
	if got := s.Daemon.PortValue(); got != DefaultDaemonPort {
		t.Errorf("Daemon.PortValue() = %d, want %d", got, DefaultDaemonPort)
	}
}

func TestShouldDisableDaemonWhenEnabledIsFalse(t *testing.T) {
	s, err := DecodeSettings([]byte(`{"daemon":{"enabled":false}}`))
	if err != nil {
		t.Fatalf("DecodeSettings error: %v", err)
	}
	if s.DaemonEnabled() {
		t.Error("DaemonEnabled() = true, want false")
	}
}

func TestShouldDecodeDaemonModeAndPort(t *testing.T) {
	s, err := DecodeSettings([]byte(`{"daemon":{"type":"udp","port":9000}}`))
	if err != nil {
		t.Fatalf("DecodeSettings error: %v", err)
	}
	if got := s.Daemon.Mode(); got != DaemonUDP {
		t.Errorf("Daemon.Mode() = %q, want %q", got, DaemonUDP)
	}
	if got := s.Daemon.PortValue(); got != 9000 {
		t.Errorf("Daemon.PortValue() = %d, want 9000", got)
	}
}

func TestShouldRejectInvalidDaemonTypeOrPort(t *testing.T) {
	if _, err := DecodeSettings([]byte(`{"daemon":{"type":"tcp"}}`)); err == nil {
		t.Error("DecodeSettings error = nil, want invalid daemon type")
	}
	if _, err := DecodeSettings([]byte(`{"daemon":{"port":70000}}`)); err == nil {
		t.Error("DecodeSettings error = nil, want invalid daemon port")
	}
}
