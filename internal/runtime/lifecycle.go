package runtime

import (
	"context"
	"time"
)

// DefaultShutdownTimeout bounds Shutdown when the caller passes a nil context.
const DefaultShutdownTimeout = 5 * time.Second

// shutdownContext returns ctx, or a five-second timeout context when nil.
func shutdownContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx != nil {
		return ctx, func() {}
	}
	return context.WithTimeout(context.Background(), DefaultShutdownTimeout)
}

// Shutdown stops the pool gracefully: it stops accepting jobs, drains queued
// jobs, and waits for workers to exit. A nil context waits up to
// DefaultShutdownTimeout.
func (p *Pool) Shutdown(ctx context.Context) error {
	ctx, cancel := shutdownContext(ctx)
	defer cancel()
	return p.Close(ctx)
}

// Shutdown stops every slot and waits for its goroutine to exit. A nil context
// waits up to DefaultShutdownTimeout.
func (m *Manager) Shutdown(ctx context.Context) error {
	ctx, cancel := shutdownContext(ctx)
	defer cancel()
	return m.Close(ctx)
}

// Shutdown releases the QuickJS runtime.
func (r *Runtime) Shutdown() {
	r.Close()
}

// Shutdown releases the VM held by the codemode tool.
func (t *CodemodeTool) Shutdown() {
	t.Close()
}
