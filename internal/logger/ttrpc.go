package logger

import (
	"fmt"
	"io"
	"sort"
	"strings"

	ctrlog "github.com/containerd/log"
)

// ttrpcHook forwards logrus records from ttrpc into the ox logger under the
// ttrpc scope. Without it ttrpc writes straight to stderr through logrus,
// which bypasses the level filter and Disable, so ttrpc errors paint over the
// TUI.
type ttrpcHook struct {
	scope *Scope
}

func (h ttrpcHook) Levels() []ctrlog.Level {
	return []ctrlog.Level{
		ctrlog.PanicLevel,
		ctrlog.FatalLevel,
		ctrlog.ErrorLevel,
		ctrlog.WarnLevel,
		ctrlog.InfoLevel,
		ctrlog.DebugLevel,
		ctrlog.TraceLevel,
	}
}

func (h ttrpcHook) Fire(entry *ctrlog.Entry) error {
	h.scope.logf(oxLevel(entry.Level), "%s", formatTTRPCMessage(entry))
	return nil
}

// oxLevel maps a logrus level onto the ox logger level. logrus counts down
// from panic to trace, so lower values are more severe.
func oxLevel(level ctrlog.Level) Level {
	switch {
	case level <= ctrlog.ErrorLevel:
		return LevelError
	case level == ctrlog.WarnLevel:
		return LevelWarn
	case level == ctrlog.InfoLevel:
		return LevelInfo
	default:
		return LevelDebug
	}
}

// formatTTRPCMessage renders the entry message followed by its fields sorted
// by key so log output stays stable.
func formatTTRPCMessage(entry *ctrlog.Entry) string {
	if len(entry.Data) == 0 {
		return entry.Message
	}
	keys := make([]string, 0, len(entry.Data))
	for key := range entry.Data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(entry.Message)
	for _, key := range keys {
		fmt.Fprintf(&b, " %s=%v", key, entry.Data[key])
	}
	return b.String()
}

// hookTTRPC installs the ttrpc logrus hook and silences its own output.
// logrus' level is lowered so every record reaches the hook; the ox level
// decides what is emitted.
func hookTTRPC() {
	ctrlog.L.Logger.SetOutput(io.Discard)
	ctrlog.L.Logger.AddHook(ttrpcHook{scope: NewScope("ttrpc")})
	_ = ctrlog.SetLevel("trace")
}
