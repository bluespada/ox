package app

import (
	"context"
	"errors"
	"io"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	coreskills "github.com/bluespada/ox/internal/core/skills"
	"github.com/bluespada/ox/internal/runtime"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/sessions"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tools"
	"github.com/bluespada/ox/internal/tools/edit"
	"github.com/bluespada/ox/internal/tools/read"
	"github.com/bluespada/ox/internal/tools/shell"
	skilltools "github.com/bluespada/ox/internal/tools/skills"
	"github.com/bluespada/ox/internal/tools/write"
)

// turnOutput is where a turn reports its visible output. The line-mode
// terminal and the TUI sink implement the same events differently: lines of
// text for the terminal, structured transcript entries for the TUI.
type turnOutput interface {
	Text(delta string) error
	Newline() error
	ToolStart(name, args string) error
	ToolEnd(name, result, errText string) error
	ToolCancel(name string) error
	// Writer receives raw tool-runtime output such as codemode trace lines.
	Writer() io.Writer
}

// lineTurnOutput writes the turn as plain lines to the line-mode terminal.
type lineTurnOutput struct {
	term interface {
		Write(string) error
		WriteLine(string) error
	}
	out io.Writer
}

func (o lineTurnOutput) Writer() io.Writer { return o.out }

func (o lineTurnOutput) Text(delta string) error { return o.term.Write(delta) }

func (o lineTurnOutput) Newline() error { return o.term.WriteLine("") }

func (o lineTurnOutput) ToolStart(name, args string) error {
	line := "tool_call_start: " + name
	if args != "" {
		line += " " + args
	}
	return o.term.WriteLine(line)
}

func (o lineTurnOutput) ToolEnd(name, result, errText string) error {
	line := "tool_call_end: " + name
	if errText != "" {
		line += " error: " + errText
	} else if result != "" {
		line += " " + result
	}
	return o.term.WriteLine(line)
}

func (o lineTurnOutput) ToolCancel(name string) error {
	return o.term.WriteLine("tool_call_canceled: " + name)
}

func (a *App) runTurn(ctx context.Context, text string) error {
	return a.runTurnTo(ctx, text, lineTurnOutput{term: a.term, out: a.out})
}

func (a *App) runTurnTo(ctx context.Context, text string, out turnOutput) error {
	return a.runTurnWith(ctx, text, out, agent.Hooks{})
}

// runTurnHooks runs one controller-started turn on the screen: output goes to
// the bus, so the screen's subscription folds it into the store.
func (a *App) runTurnHooks(ctx context.Context, text string, hooks agent.Hooks) ([]agent.Step, error) {
	return a.runTurnSteps(ctx, text, discardTurnOutput{}, hooks)
}

func (a *App) runTurnWith(ctx context.Context, text string, out turnOutput, hooks agent.Hooks) error {
	_, err := a.runTurnSteps(ctx, text, out, hooks)
	return err
}

func (a *App) runTurnSteps(ctx context.Context, text string, out turnOutput, hooks agent.Hooks) ([]agent.Step, error) {
	selected, err := a.selectCurrentModel()
	if err != nil {
		return nil, err
	}
	streamFn, err := selected.streamFunc(a.providerRegistry(), a.httpClient, a.lookupEnv)
	if err != nil {
		return nil, err
	}
	streamFn = a.pooledStream(streamFn)
	skillRegistry := a.skillRegistry()
	list := a.buildTools(skillRegistry)
	layer := a.runtimeLayer()
	list = a.poolTools(list)
	system, err := a.buildSystemPrompt(&selected, skillRegistry)
	if err != nil {
		return nil, err
	}
	store, err := a.ensureStore()
	if err != nil {
		return nil, err
	}
	if store != nil && a.agentID != "" && store.AgentID() != a.agentID.String() {
		if err := store.SetAgentID(a.agentID.String()); err != nil {
			return nil, err
		}
	}
	request := a.buildRequest(&selected, text, system)
	if store != nil {
		user := transport.Message{Role: transport.RoleUser, Text: text}
		if _, err := store.AppendMessage(&user, sessions.MessageMeta{}); err != nil {
			return nil, err
		}
	}
	seq := hooks.Seq
	if seq == nil {
		seq = &agent.Seq{}
	}
	publish := func(ev payload.TurnEvent) {
		ev.Agent = a.agentID.String()
		ev.Seq = seq.Next()
		a.emit(ev.Type, ev)
	}
	printed := false
	onEvent := func(ev transport.Event) error {
		switch ev.Type {
		case events.EventReasoningDelta:
			if ev.Delta == "" {
				return nil
			}
			publish(payload.TurnEvent{Type: events.EventReasoningDelta})
			return nil
		case events.EventTextDelta:
			if ev.Delta == "" {
				return nil
			}
			publish(payload.TurnEvent{Type: events.EventTextDelta, Text: ev.Delta})
			if err := out.Text(ev.Delta); err != nil {
				return err
			}
			printed = true
		case events.EventDone, events.EventError:
			done := payload.TurnEvent{Type: ev.Type, Error: ev.Error}
			if ev.Message != nil {
				done.Message = ev.Message.Text
			}
			publish(done)
			if !printed {
				return nil
			}
			printed = false
			return out.Newline()
		case events.EventToolCallStart:
			if ev.ToolCall == nil {
				return nil
			}
			publish(payload.TurnEvent{Type: events.EventToolCallStart, Name: ev.ToolCall.Name, Arguments: ev.ToolCall.Arguments})
			return out.ToolStart(ev.ToolCall.Name, string(ev.ToolCall.Arguments))
		case events.EventToolCallEnd:
			if ev.ToolCall == nil {
				return nil
			}
			publish(payload.TurnEvent{Type: events.EventToolCallEnd, Name: ev.ToolCall.Name, Result: ev.Result, Error: ev.Error})
			return out.ToolEnd(ev.ToolCall.Name, ev.Result, ev.Error)
		case events.EventToolCallCanceled:
			if ev.ToolCall == nil {
				return nil
			}
			publish(payload.TurnEvent{Type: events.EventToolCallCanceled, Name: ev.ToolCall.Name, Canceled: true})
			return out.ToolCancel(ev.ToolCall.Name)
		}
		return nil
	}
	onStep := func(step agent.Step) error {
		if step.Usage != nil {
			step.Usage.Cost = config.CalculateCost(selected.model.Cost, step.Usage)
			if hooks.OnUsage != nil {
				hooks.OnUsage(step.Usage, selected.model.MaxContext)
			}
		}
		if store == nil {
			return nil
		}
		meta := sessions.MessageMeta{
			Model:      step.Model,
			StopReason: step.StopReason,
			Error:      step.Error,
			Usage:      step.Usage,
		}
		_, err := store.AppendMessage(&step.Message, meta)
		return err
	}
	lease, release, err := layer.slots.Borrow(ctx, func() *runtime.CodemodeTool {
		return a.buildCodemode(list, out.Writer())
	})
	if err != nil {
		return nil, err
	}
	defer release()
	codemode := &leasedCodemode{lease: lease}
	built := a.buildAgent(onStep, codemode, hooks)
	if hooks.OnAgent != nil {
		hooks.OnAgent(built)
	}
	steps, err := built.Run(ctx, streamFn, request, onEvent)
	if err != nil {
		if errors.Is(err, agent.ErrCanceled) {
			publish(payload.TurnEvent{Type: events.EventTurnCanceled, Error: "canceled"})
		} else {
			publish(payload.TurnEvent{Type: events.EventTurnEnd, Error: err.Error()})
		}
		if printed {
			_ = out.Newline()
		}
		return nil, err
	}
	publish(payload.TurnEvent{Type: events.EventTurnEnd})
	if store != nil {
		return nil, nil
	}
	user := transport.Message{Role: transport.RoleUser, Text: text}
	a.history = append(a.history, user)
	for i := range steps {
		a.history = append(a.history, steps[i].Message)
	}
	return steps, nil
}

func (a *App) buildCodemode(list []tools.Tool, out io.Writer) *runtime.CodemodeTool {
	options := a.runtimeOptions()
	options.Stdout = out
	options.Stderr = out
	return runtime.NewCodemodeTool(&options, out, list...)
}

func (a *App) buildAgent(onStep func(agent.Step) error, codemode agent.Tool, hooks agent.Hooks) *agent.Agent {
	return agent.New(a.agentID, agent.Options{
		Tools:       []agent.Tool{codemode},
		OnStep:      onStep,
		Steering:    hooks.Steering,
		FollowUp:    hooks.FollowUp,
		OnDelivered: hooks.OnDelivered,
	})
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
