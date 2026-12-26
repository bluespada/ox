package config

import "fmt"

// Runtime configures the embedded JavaScript runtime.
type Runtime struct {
	MemoryLimit        int    `json:"memoryLimit,omitempty"`
	MaxStackSize       int    `json:"maxStackSize,omitempty"`
	MaxExecutionTime   int    `json:"maxExecutionTime,omitempty"`
	GCThreshold        int    `json:"gcThreshold,omitempty"`
	DisableBuildCache  bool   `json:"disableBuildCache,omitempty"`
	CloseOnContextDone bool   `json:"closeOnContextDone,omitempty"`
	CacheDir           string `json:"cacheDir,omitempty"`
	// PoolSize bounds the blocking worker pool. Zero uses half of GOMAXPROCS,
	// floored, at least 1.
	PoolSize int `json:"poolSize,omitempty"`
	// Slots bounds the live QuickJS instances. Zero uses half of GOMAXPROCS,
	// floored, at least 1.
	Slots   int      `json:"slots,omitempty"`
	Sandbox *Sandbox `json:"sandbox,omitempty"`
}

// Sandbox toggles runtime host access. Nil fields keep the runtime default.
type Sandbox struct {
	DisableFS   *bool `json:"disableFs,omitempty"`
	DisableTime *bool `json:"disableTime,omitempty"`
}

func (r *Runtime) validate() error {
	if r == nil {
		return nil
	}
	if r.MemoryLimit < 0 || r.MaxStackSize < 0 || r.MaxExecutionTime < 0 || r.GCThreshold < 0 {
		return fmt.Errorf("%w: negative runtime limit", ErrInvalidSettings)
	}
	if r.PoolSize < 0 || r.Slots < 0 {
		return fmt.Errorf("%w: negative runtime pool size or slots", ErrInvalidSettings)
	}
	return nil
}
