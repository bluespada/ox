package runtime

import "context"

// Job is one unit of blocking work the agent offloads to the work pool: a
// provider stream, a tool call, or a summarization request. The agent never
// runs a Job on its actor goroutine.
type Job struct {
	// Eval marks a codemode evaluation that needs a QuickJS slot; a plain
	// blocking job such as shell holds only a pool worker.
	Eval bool
	// Run does the job with the pool worker's context. When Eval is set and a
	// slot was borrowed, tool holds the turn's CodemodeTool.
	Run func(ctx context.Context, tool *CodemodeTool) error
}

// Result is the outcome of a Job.
type Result struct {
	Err error
}

// Scheduler is what the agent calls to run blocking work. The app satisfies
// it with the work pool and slot manager; the agent stays testable without
// either.
type Scheduler interface {
	// Run executes job off the caller's goroutine and returns its result.
	// The call waits for a pool worker, never rejecting for load.
	Run(ctx context.Context, job Job) Result
}
