package runtime

import (
	"context"
	"io"

	"github.com/bluespada/qjs"

	"github.com/bluespada/ox/internal/core/bus"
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
	// MaxOutputChars bounds each tool result returned to the model. Zero uses
	// DefaultMaxOutputChars.
	MaxOutputChars int
	// Bus receives tool lifecycle events and cancellation signals. Nil
	// disables bus integration.
	Bus *bus.Bus
	// Middleware observes tool calls around execution. Nil uses no custom
	// middleware; bus event hooks are still added when Bus is set.
	Middleware *ToolMiddleware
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
