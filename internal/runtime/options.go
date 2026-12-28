package runtime

import (
	"context"
	"io"

	"github.com/bluespada/qjs"

	"github.com/bluespada/ox/internal/protocol"
)

// Default runtime limits.
const (
	DefaultMemoryLimit      = 64 << 20 // 64 MiB heap
	DefaultMaxStackSize     = 1 << 20  // 1 MiB JavaScript stack
	DefaultMaxExecutionTime = 180_000  // 3 minutes per call
)

// Options configure one runtime instance and one codemode call.
type Options struct {
	MemoryLimit        int
	MaxStackSize       int
	MaxExecutionTime   int
	GCThreshold        int
	DisableBuildCache  bool
	CacheDir           string
	CloseOnContextDone bool
	Context            context.Context
	Stdout             io.Writer
	Stderr             io.Writer
	CWD                string
	DisableFS          bool
	DisableClock       bool
	// MaxOutputChars bounds the total text the tool calls of one codemode
	// invocation return to the script, split evenly (floor division) across
	// the calls the script makes. Zero uses DefaultMaxOutputChars; negative
	// disables the limit.
	MaxOutputChars int
	// Emitter publishes tool lifecycle events by name; nil disables event
	// publishing.
	Emitter EventEmitter
	// CancelSignals registers the callback the runtime calls to cancel the
	// running codemode call, returning the function that removes it. Nil
	// disables external cancellation.
	CancelSignals func(onCancel func(name string)) (remove func(), err error)
	// Middleware observes tool calls around execution. Nil uses no custom
	// middleware; emitter hooks are still added when Emitter is set.
	Middleware *ToolMiddleware
}

// EventEmitter publishes one event topic with its payload. The app supplies
// one backed by its transport.
type EventEmitter interface {
	Emit(topic protocol.Topic, event any)
}

// DefaultOptions returns bounded sandboxed runtime defaults.
func DefaultOptions() Options {
	return Options{
		MemoryLimit:      DefaultMemoryLimit,
		MaxStackSize:     DefaultMaxStackSize,
		MaxExecutionTime: DefaultMaxExecutionTime,
		DisableFS:        true,
		DisableClock:     true,
	}
}

// withDefaults fills zero numeric limits so an empty Options stays bounded.
func (o *Options) withDefaults() Options {
	opts := *o
	if opts.MemoryLimit == 0 {
		opts.MemoryLimit = DefaultMemoryLimit
	}
	if opts.MaxStackSize == 0 {
		opts.MaxStackSize = DefaultMaxStackSize
	}
	if opts.MaxExecutionTime == 0 {
		opts.MaxExecutionTime = DefaultMaxExecutionTime
	}
	if opts.MaxOutputChars == 0 {
		opts.MaxOutputChars = DefaultMaxOutputChars
	}
	return opts
}

func (o *Options) qjsOption() qjs.Option {
	return qjs.Option{
		CWD:                o.CWD,
		Context:            o.Context,
		CloseOnContextDone: o.CloseOnContextDone,
		DisableBuildCache:  o.DisableBuildCache,
		CacheDir:           o.CacheDir,
		MemoryLimit:        o.MemoryLimit,
		MaxStackSize:       o.MaxStackSize,
		MaxExecutionTime:   o.MaxExecutionTime,
		GCThreshold:        o.GCThreshold,
		Stdout:             o.Stdout,
		Stderr:             o.Stderr,
		DisableFS:          o.DisableFS,
		DisableClock:       o.DisableClock,
	}
}
