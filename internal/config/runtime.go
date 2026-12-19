package config

import "fmt"

// Runtime configures the embedded JavaScript runtime.
type Runtime struct {
	MemoryLimit        int      `json:"memoryLimit,omitempty"`
	MaxStackSize       int      `json:"maxStackSize,omitempty"`
	MaxExecutionTime   int      `json:"maxExecutionTime,omitempty"`
	GCThreshold        int      `json:"gcThreshold,omitempty"`
	DisableBuildCache  bool     `json:"disableBuildCache,omitempty"`
	CloseOnContextDone bool     `json:"closeOnContextDone,omitempty"`
	CacheDir           string   `json:"cacheDir,omitempty"`
	Sandbox            *Sandbox `json:"sandbox,omitempty"`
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
	return nil
}
