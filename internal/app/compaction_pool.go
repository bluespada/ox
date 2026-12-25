package app

import (
	"context"
	"errors"

	oxruntime "github.com/bluespada/ox/internal/runtime"
)

// compactionCall is the reusable PoolTask for compactSession, so a compaction
// submit allocates neither a closure nor a job. A compaction already in
// flight wins; the second request is reported and skipped by
// compactActiveSession.
type compactionCall struct {
	app    *App
	reason string
	job    oxruntime.PoolJob
}

func (c *compactionCall) Run(jobCtx context.Context) error {
	if _, err := c.app.compactActiveSession(jobCtx, c.reason); errors.Is(err, ErrCompactionRunning) {
		c.app.compactorGuard().NewCycle().EmitError(c.reason, ErrCompactionRunning.Error())
	}
	return nil
}

// compactSession runs one compaction as a blocking pool job, so the provider
// call never escapes the pool bound and the caller returns at once.
func (a *App) compactSession(ctx context.Context, reason string) {
	pool := a.runtimeLayer().pool
	call := &compactionCall{app: a, reason: reason}
	job := &oxruntime.PoolJob{Ctx: ctx, Task: call}
	if err := pool.SubmitBlocking(ctx, job); err != nil {
		a.compactorGuard().NewCycle().EmitError(reason, err.Error())
	}
}
