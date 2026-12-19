package app

import (
	"context"

	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/runtime"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/transport"
)

func (a *App) runTurn(ctx context.Context, text string) error {
	selected, err := a.selectCurrentModel()
	if err != nil {
		return err
	}
	streamFn, err := selected.streamFunc(a.httpClient, a.lookupEnv)
	if err != nil {
		return err
	}
	system, err := a.buildSystemPrompt(&selected)
	if err != nil {
		return err
	}
	request := a.buildRequest(&selected, text, system)
	printed := false
	onEvent := func(ev transport.Event) error {
		if ev.Type != "" {
			_ = a.bus.Emit(ev.Type, ev)
		}
		switch ev.Type {
		case events.EventTextDelta:
			if ev.Delta == "" {
				return nil
			}
			if err := a.term.Write(ev.Delta); err != nil {
				return err
			}
			printed = true
		case events.EventDone, events.EventError:
			if !printed {
				return nil
			}
			printed = false
			return a.term.WriteLine("")
		case events.EventToolCallStart:
			if ev.ToolCall == nil {
				return nil
			}
			line := "tool_call_start: " + ev.ToolCall.Name
			if len(ev.ToolCall.Arguments) > 0 {
				line += " " + string(ev.ToolCall.Arguments)
			}
			return a.term.WriteLine(line)
		case events.EventToolCallEnd:
			if ev.ToolCall == nil {
				return nil
			}
			line := "tool_call_end: " + ev.ToolCall.Name
			if ev.Error != "" {
				line += " error: " + ev.Error
			} else if ev.Result != "" {
				line += " " + ev.Result
			}
			return a.term.WriteLine(line)
		}
		return nil
	}
	steps, err := a.buildAgent().Run(ctx, streamFn, request, onEvent)
	if err != nil {
		if printed {
			_ = a.term.WriteLine("")
		}
		return err
	}
	return a.persistTurn(text, steps)
}

func (a *App) buildAgent() *agent.Agent {
	options := a.runtimeOptions()
	return agent.New(agent.Options{Tools: []agent.Tool{runtime.NewCodemodeTool(&options, a.out)}})
}

// runtimeOptions applies runtime settings over sandboxed defaults.
func (a *App) runtimeOptions() runtime.Options {
	opts := runtime.DefaultOptions()
	opts.CWD = a.cwd
	opts.Stdout = a.out
	opts.Stderr = a.errOut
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
		Effort:   a.effort(),
	}
}

func (a *App) persistTurn(text string, steps []agent.Step) error {
	user := transport.Message{Role: transport.RoleUser, Text: text}
	if a.store == nil {
		a.history = append(a.history, user)
		for i := range steps {
			a.history = append(a.history, steps[i].Message)
		}
		return nil
	}
	if _, err := a.store.AppendMessage(&user, sessions.MessageMeta{}); err != nil {
		return err
	}
	for i := range steps {
		step := &steps[i]
		meta := sessions.MessageMeta{
			Model:      step.Model,
			StopReason: step.StopReason,
			Error:      step.Error,
			Usage:      step.Usage,
		}
		if _, err := a.store.AppendMessage(&step.Message, meta); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) messages() []transport.Message {
	if a.store != nil {
		return a.store.Transcript()
	}
	return append([]transport.Message(nil), a.history...)
}
