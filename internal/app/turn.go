package app

import (
	"context"
	"io"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	coreskills "github.com/bluespada/ox/internal/core/skills"
	"github.com/bluespada/ox/internal/runtime"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tools"
	"github.com/bluespada/ox/internal/tools/edit"
	"github.com/bluespada/ox/internal/tools/read"
	"github.com/bluespada/ox/internal/tools/shell"
	skilltools "github.com/bluespada/ox/internal/tools/skills"
	"github.com/bluespada/ox/internal/tools/write"
)

func (a *App) runTurn(ctx context.Context, text string) error {
	return a.runTurnTo(ctx, text, agent.NewLineOutput(a.term, a.out), agent.Hooks{})
}

// runTurnTo runs one turn. The agent package owns the turn loop: publishing
// events, persisting steps, and settling the turn end. This function only
// assembles the turn's dependencies.
func (a *App) runTurnTo(ctx context.Context, text string, out agent.TurnOutput, hooks agent.Hooks) error {
	selected, err := a.selectCurrentModel()
	if err != nil {
		return err
	}
	streamFn, err := selected.streamFunc(a.providerRegistry(), a.httpClient, a.lookupEnv)
	if err != nil {
		return err
	}
	streamFn = a.pooledStream(streamFn)
	skillRegistry := a.skillRegistry()
	list := a.buildTools(skillRegistry)
	layer := a.runtimeLayer()
	list = a.poolTools(list)
	system, err := a.buildSystemPrompt(&selected, skillRegistry)
	if err != nil {
		return err
	}
	store, err := a.ensureStore()
	if err != nil {
		return err
	}
	if store != nil && a.agentID != "" && store.AgentID() != a.agentID.String() {
		if err := store.SetAgentID(a.agentID.String()); err != nil {
			return err
		}
	}
	request := a.buildRequest(&selected, text, system)
	turn := agent.Turn{
		AgentID:       a.agentID,
		Seq:           hooks.Seq,
		Request:       request,
		Stream:        streamFn,
		Emit:          func(ev payload.TurnEvent) { a.emit(ev.Type, ev) },
		Hooks:         hooks,
		Store:         store,
		UserText:      text,
		ContextWindow: selected.model.MaxContext,
		Cost: func(usage *transport.Usage) *transport.Cost {
			return config.CalculateCost(selected.model.Cost, usage)
		},
	}
	turn.Borrow = func(ctx context.Context, out io.Writer) (agent.Tool, func(), error) {
		lease, release, err := layer.slots.Borrow(ctx, func() *runtime.CodemodeTool {
			return a.buildCodemode(list, out)
		})
		if err != nil {
			return nil, nil, err
		}
		return &leasedCodemode{lease: lease}, release, nil
	}
	steps, err := agent.RunTurn(ctx, turn, out)
	if err != nil {
		return err
	}
	if store == nil {
		user := transport.Message{Role: transport.RoleUser, Text: text}
		a.history = append(a.history, user)
		for i := range steps {
			a.history = append(a.history, steps[i].Message)
		}
	}
	return nil
}

func (a *App) buildCodemode(list []tools.Tool, out io.Writer) *runtime.CodemodeTool {
	options := a.runtimeOptions()
	options.Stdout = out
	options.Stderr = out
	return runtime.NewCodemodeTool(&options, out, list...)
}

// buildTools returns the tools bound as codemode opcodes for one turn.
func (a *App) buildTools(skillRegistry *coreskills.Registry) []tools.Tool {
	shellPath := a.shellPath()
	var list []tools.Tool
	list = append(list, shell.New(a.cwd, shellPath)...)
	list = append(list, read.New(a.cwd)...)
	list = append(list, write.New(a.cwd)...)
	list = append(list, edit.New(a.cwd)...)
	list = append(list, skilltools.New(skillRegistry)...)
	return list
}

// runtimeOptions applies runtime settings over sandboxed defaults.
func (a *App) runtimeOptions() runtime.Options {
	opts := runtime.DefaultOptions()
	opts.CWD = a.cwd
	opts.Stdout = a.out
	opts.Stderr = a.errOut
	if a.bus != nil {
		opts.Emitter = busEmitter{a.bus}
		opts.CancelSignals = busCancelSignals(a.bus)
	}
	if snapshot := a.currentSnapshot(); snapshot != nil && snapshot.Settings != nil && snapshot.Settings.Runtime != nil {
		settings := snapshot.Settings.Runtime
		if settings.MemoryLimit > 0 {
			opts.MemoryLimit = settings.MemoryLimit
		}
		if settings.MaxStackSize > 0 {
			opts.MaxStackSize = settings.MaxStackSize
		}
		if settings.MaxExecutionTime > 0 {
			opts.MaxExecutionTime = settings.MaxExecutionTime
		}
		if settings.GCThreshold > 0 {
			opts.GCThreshold = settings.GCThreshold
		}
		opts.DisableBuildCache = settings.DisableBuildCache
		opts.CloseOnContextDone = settings.CloseOnContextDone
		if settings.CacheDir != "" {
			opts.CacheDir = settings.CacheDir
		}
		if settings.Sandbox != nil {
			if settings.Sandbox.DisableFS != nil {
				opts.DisableFS = *settings.Sandbox.DisableFS
			}
			if settings.Sandbox.DisableTime != nil {
				opts.DisableClock = *settings.Sandbox.DisableTime
			}
		}
	}
	return opts
}

func (a *App) buildRequest(selected *selection, text, system string) *transport.Request {
	history := a.messages()
	messages := make([]transport.Message, 0, len(history)+1)
	messages = append(messages, history...)
	messages = append(messages, transport.Message{Role: transport.RoleUser, Text: text})
	return &transport.Request{
		Model:    selected.transportModel(),
		System:   system,
		Messages: messages,
		Effort:   a.fitEffort(selected),
	}
}

func (a *App) messages() []transport.Message {
	if store := a.activeStore(); store != nil {
		return store.Transcript()
	}
	return append([]transport.Message(nil), a.history...)
}
