package config

import "fmt"

const (
	// DaemonIPC selects the Unix-socket transport.
	DaemonIPC = "ipc"
	// DaemonUDP selects the UDP transport.
	DaemonUDP = "udp"
	// DefaultDaemonPort is used when daemon.port is omitted.
	DefaultDaemonPort = 15599
)

// Daemon configures whether ox uses the background daemon and how it connects.
// A nil Enabled keeps the daemon on, which is the default.
type Daemon struct {
	Enabled *bool  `json:"enabled,omitempty"`
	Type    string `json:"type,omitempty"`
	Port    int    `json:"port,omitempty"`
}

func (d *Daemon) validate() error {
	if d == nil {
		return nil
	}
	switch d.Type {
	case "", DaemonIPC, DaemonUDP:
	default:
		return fmt.Errorf("%w: daemon type %q must be ipc or udp", ErrInvalidSettings, d.Type)
	}
	if d.Port < 0 || d.Port > 65535 {
		return fmt.Errorf("%w: daemon port %d must be 1-65535", ErrInvalidSettings, d.Port)
	}
	return nil
}

// Mode returns the daemon transport, defaulting to ipc.
func (d *Daemon) Mode() string {
	if d == nil || d.Type == "" {
		return DaemonIPC
	}
	return d.Type
}

// PortValue returns the daemon port, defaulting to DefaultDaemonPort.
func (d *Daemon) PortValue() int {
	if d == nil || d.Port == 0 {
		return DefaultDaemonPort
	}
	return d.Port
}

// DaemonEnabled reports whether ox should use the daemon by default. It is
// true when the daemon section or its enabled field is omitted, and false
// only when settings explicitly set daemon.enabled to false.
func (s *Settings) DaemonEnabled() bool {
	return s != nil && (s.Daemon == nil || s.Daemon.Enabled == nil || *s.Daemon.Enabled)
}
