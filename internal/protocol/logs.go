package protocol

import "time"

// LogLine is one daemon log record published on the logs channel so a client
// can follow the daemon log over the socket.
type LogLine struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Scope   string    `json:"scope"`
	Message string    `json:"message"`
}
