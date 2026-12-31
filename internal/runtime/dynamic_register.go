package runtime

import (
	"context"
	"errors"
	"fmt"

	"github.com/bluespada/ox/internal/tools"
)

// ErrRuntimeBusy reports a dynamic register or unregister attempted while a
// codemode Call holds the run token. Registration is refused rather than
// queued: the caller retries at the next turn boundary.
var ErrRuntimeBusy = errors.New("runtime: busy")

// Register adds one tool to the registry and, when a VM already exists,
// binds it as a global immediately. It refuses with ErrRuntimeBusy while a
// Call holds the run token, so a busy VM is never mutated under a running
// script. A duplicate name is an error; callers resolve collisions first.
func (t *CodemodeTool) Register(tool tools.Function) error {
	if tool == nil {
		return fmt.Errorf("%w: nil tool", ErrInvalidTool)
	}
	if t.closed.Load() {
		return ErrClosed
	}
	select {
	case <-t.run:
	default:
		return fmt.Errorf("%w: registration refused while a call is in flight", ErrRuntimeBusy)
	}
	defer func() { t.run <- struct{}{} }()
	name := tool.Definition().Name
	if _, exists := t.registry.Lookup(name); exists {
		return fmt.Errorf("%w: tool %s already registered", ErrInvalidTool, name)
	}
	if vm := t.vm.Load(); vm != nil && vm.rt != nil {
		if err := bindOneTool(vm.rt, tool,
			func() context.Context { return t.activeContext(context.Background()) },
			t.middleware, t.setCurrentTool, t.activeBudget, t.recordCall); err != nil {
			return err
		}
	}
	t.registry.Register(tool)
	return nil
}

// Unregister removes one tool from the registry and deletes its global from
// the live VM when one exists. Same busy contract as Register.
func (t *CodemodeTool) Unregister(name string) error {
	if t.closed.Load() {
		return ErrClosed
	}
	select {
	case <-t.run:
	default:
		return fmt.Errorf("%w: unregister refused while a call is in flight", ErrRuntimeBusy)
	}
	defer func() { t.run <- struct{}{} }()
	if vm := t.vm.Load(); vm != nil && vm.rt != nil {
		vm.rt.rt.Context().Global().DeleteProperty(name)
	}
	t.registry.Unregister(name)
	return nil
}
