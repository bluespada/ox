package agent

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

// abortNotice is the notice row a canceled turn commits beside its staged
// messages, so a resumed transcript still shows that the turn was canceled.
const abortNotice = "aborted"

// TurnOutput is where a turn reports its visible output. The line-mode
// terminal and the TUI sink implement the same events differently: lines of
// text for the terminal, structured transcript entries for the TUI.
type TurnOutput interface {
	Text(delta string) error
	Newline() error
	ToolStart(name, args string) error
	ToolEnd(name, result, errText string) error
	ToolCancel(name string) error
	// Writer receives raw tool-runtime output such as codemode trace lines.
	Writer() io.Writer
}

// LineTerminal is the subset of the line-mode terminal a LineOutput writes to.
type LineTerminal interface {
	Write(text string) error
	WriteLine(text string) error
}

// LineOutput writes a turn as plain lines to the line-mode terminal.
type LineOutput struct {
	term LineTerminal
	out  io.Writer
}

// NewLineOutput builds the line-mode output over term, with raw tool output
// written to out.
func NewLineOutput(term LineTerminal, out io.Writer) LineOutput {
	return LineOutput{term: term, out: out}
}

func (o LineOutput) Writer() io.Writer { return o.out }

func (o LineOutput) Text(delta string) error { return o.term.Write(delta) }

func (o LineOutput) Newline() error { return o.term.WriteLine("") }

func (o LineOutput) ToolStart(name, args string) error {
	line := "tool_call_start: " + name
	if args != "" {
		line += " " + args
	}
	return o.term.WriteLine(line)
}

func (o LineOutput) ToolEnd(name, result, errText string) error {
	line := "tool_call_end: " + name
	if errText != "" {
		line += " error: " + errText
	} else if result != "" {
		line += " " + result
	}
	return o.term.WriteLine(line)
}

func (o LineOutput) ToolCancel(name string) error {
	return o.term.WriteLine("tool_call_canceled: " + name)
}

// DiscardOutput is a TurnOutput that writes nothing.
type DiscardOutput struct{}

func (DiscardOutput) Text(string) error                    { return nil }
func (DiscardOutput) Newline() error                       { return nil }
func (DiscardOutput) ToolStart(string, string) error       { return nil }
func (DiscardOutput) ToolEnd(string, string, string) error { return nil }
func (DiscardOutput) ToolCancel(string) error              { return nil }
func (DiscardOutput) Writer() io.Writer                    { return io.Discard }

// Turn holds one turn's dependencies: the request and stream to run, the tool
// slot to borrow, and the callbacks that publish events and persist steps.
type Turn struct {
	// SessionID stamps every published turn event and names the session the
	// turn runs for.
	SessionID ID
	// ParentID is the parent session ID for a subagent's turn.
	ParentID ID
	// Seq numbers the turn's events; nil starts a fresh sequence.
	Seq *Seq
	// Request carries the model, system prompt, history, and user input.
	Request *protocol.Request
	// Stream opens the provider stream for each request.
	Stream StreamFunc
	// Borrow leases the codemode tool for the turn and returns its release.
	// Nil runs without tools.
	Borrow func(ctx context.Context, out io.Writer) (ModelTool, func(), error)
	// OnStep runs after one response completes, before the next request.
	OnStep func(Step) error
	// Emit publishes one stamped turn event; nil drops events.
	Emit func(protocol.TurnEvent)
	// Hooks connect the turn to steering, follow-up, and the controller.
	Hooks Hooks
	// Store persists the user message and each completed step; nil keeps the
	// turn off disk.
	Store *sessions.Store
	// UserText is the prompt recorded in Store before the first request.
	UserText string
	// ContextWindow is the model's context window, handed to Hooks.OnUsage.
	ContextWindow int
	// SessionUsage and SessionTurns are the session's persisted totals before
	// this turn, so each published UsageState carries the full session view.
	SessionUsage protocol.Usage
	SessionTurns int
	// SessionCWD is the session's working directory, carried on every usage
	// snapshot so a client always shows the directory the session runs in.
	SessionCWD string
	// Cost prices one response at the model's rates; nil leaves cost unset.
	Cost func(usage *protocol.Usage) *protocol.Cost
	// Now is the clock for turn, reasoning, and tool durations; nil uses
	// time.Now.
	Now func() time.Time
}

// RunTurn runs one turn: it publishes the turn's events, runs the agent until
// the model stops calling tools, and publishes the turn end. It returns the
// completed steps.
func RunTurn(ctx context.Context, t *Turn, out TurnOutput) ([]Step, error) {
	if out == nil {
		out = DiscardOutput{}
	}
	now := t.Now
	if now == nil {
		now = time.Now
	}
	started := now()
	var turnUsage protocol.Usage
	// stepUsage is the current response's latest usage snapshot: providers
	// emit running counts mid-stream, and each one supersedes the last rather
	// than adding to it. Only a completed step adds to turnUsage.
	var stepUsage protocol.Usage
	stepCost := (*protocol.Cost)(nil)
	// lastContext is the active context size from the newest response: input
	// plus its cached reads and writes, the tokens the next request re-sends.
	var lastContext int
	// streamedChars counts the current response's text and reasoning deltas so
	// the live indicator can estimate output tokens before the provider reports
	// a usage snapshot. It resets when a step commits or a snapshot arrives.
	var streamedChars int
	seq := t.Seq
	if seq == nil {
		seq = &Seq{}
	}
	publish := func(ev protocol.TurnEvent) {
		if t.Emit == nil {
			return
		}
		ev.Session = t.SessionID.String()
		ev.Seq = seq.Next()
		t.Emit(ev)
	}
	publishUsage := func() {
		// The live snapshot carries the committed turn plus the response's
		// running count; the context size follows that response.
		current := protocol.AddUsage(turnUsage, stepUsage)
		if stepCost != nil {
			current.Cost = stepCost
		}
		contextUsed := protocol.SessionContextTokens(stepUsage)
		if stepUsage.Input+stepUsage.CacheRead+stepUsage.CacheWrite == 0 {
			// An estimate carries no prompt tokens, and a committed step has
			// just cleared its snapshot: the size is the newest response's.
			contextUsed = lastContext
		}
		state := protocol.UsageState{
			Session:       protocol.AddUsage(t.SessionUsage, current),
			Turn:          current,
			ContextUsed:   contextUsed,
			ContextWindow: t.ContextWindow,
			Turns:         t.SessionTurns,
			CWD:           t.SessionCWD,
		}
		publish(protocol.TurnEvent{Topic: protocol.TopicUsage, UsageState: &state})
	}
	// updateOutputEstimate bumps the live output count as deltas stream in: one
	// token per four runes, a lower bound the provider's own snapshot replaces
	// when it arrives. Publishing only when the count grows keeps quiet deltas
	// off the wire.
	updateOutputEstimate := func(chars int) {
		streamedChars += chars
		estimated := (streamedChars + 3) / 4
		if estimated <= stepUsage.Output {
			return
		}
		stepUsage.Output = estimated
		publishUsage()
	}
	// publishCommitted publishes the idle snapshot after the turn's rows are
	// committed: the turn count includes this turn, the running turn's counters
	// reset to zero, and the session totals include this turn's spend.
	publishCommitted := func() {
		committed := turnUsage
		stepUsage = protocol.Usage{}
		stepCost = nil
		streamedChars = 0
		state := protocol.UsageState{
			Session:       protocol.AddUsage(t.SessionUsage, committed),
			ContextUsed:   lastContext,
			ContextWindow: t.ContextWindow,
			Turns:         t.SessionTurns + 1,
			CWD:           t.SessionCWD,
		}
		publish(protocol.TurnEvent{Topic: protocol.TopicUsage, UsageState: &state})
	}
	var partial strings.Builder
	ended := false
	finish := func(topic protocol.Topic, errText string) {
		if ended {
			return
		}
		ended = true
		publish(protocol.TurnEvent{Topic: topic, Error: errText, DurationMs: now().Sub(started).Milliseconds()})
	}
	// Every return path ends the turn, so a client's turn indicator never stays
	// active with the counters of a turn that already failed.
	defer func() {
		if !ended {
			finish(protocol.TopicTurnEnd, "")
		}
	}()
	printed := false
	var reasoningStart time.Time
	var thinkingMs int64
	endReasoning := func() {
		if reasoningStart.IsZero() {
			return
		}
		thinkingMs += now().Sub(reasoningStart).Milliseconds()
		reasoningStart = time.Time{}
	}
	onEvent := func(ev protocol.Event) error {
		switch ev.Type {
		case protocol.EventReasoningDelta:
			if ev.Delta == "" {
				return nil
			}
			if reasoningStart.IsZero() {
				reasoningStart = now()
			}
			publish(protocol.TurnEvent{Topic: protocol.EventReasoningDelta, Text: ev.Delta})
			updateOutputEstimate(len(ev.Delta))
			return nil
		case protocol.EventTextDelta:
			if ev.Delta == "" {
				return nil
			}
			endReasoning()
			publish(protocol.TurnEvent{Topic: protocol.EventTextDelta, Text: ev.Delta})
			if err := out.Text(ev.Delta); err != nil {
				return err
			}
			if t.Store != nil {
				partial.WriteString(ev.Delta)
				if err := t.Store.SetPartial(partial.String()); err != nil {
					return err
				}
			}
			printed = true
			updateOutputEstimate(len(ev.Delta))
		case protocol.EventUsage:
			if ev.Usage != nil && hasUsage(ev.Usage) {
				// A provider snapshot supersedes the local estimate.
				lastContext = protocol.SessionContextTokens(*ev.Usage)
				stepUsage = *ev.Usage
				stepCost = nil
				streamedChars = 0
				publishUsage()
			}
		case protocol.EventDone, protocol.EventError:
			endReasoning()
			done := protocol.TurnEvent{Topic: protocol.Topic(ev.Type), Error: ev.Error}
			if ev.Message != nil {
				done.Message = ev.Message.Text
			}
			publish(done)
			if !printed {
				return nil
			}
			printed = false
			return out.Newline()
		case protocol.EventToolCallStart:
			if ev.ToolCall == nil {
				return nil
			}
			endReasoning()
			publish(protocol.TurnEvent{Topic: protocol.EventToolCallStart, Name: ev.ToolCall.Name, Arguments: ev.ToolCall.Arguments})
			return out.ToolStart(ev.ToolCall.Name, string(ev.ToolCall.Arguments))
		case protocol.EventToolCallEnd:
			if ev.ToolCall == nil {
				return nil
			}
			publish(protocol.TurnEvent{Topic: protocol.EventToolCallEnd, Name: ev.ToolCall.Name, Result: ev.Result, Error: ev.Error, DurationMs: ev.DurationMs})
			return out.ToolEnd(ev.ToolCall.Name, ev.Result, ev.Error)
		case protocol.EventToolCallCanceled:
			if ev.ToolCall == nil {
				return nil
			}
			publish(protocol.TurnEvent{Topic: protocol.EventToolCallCanceled, Name: ev.ToolCall.Name, Canceled: true, DurationMs: ev.DurationMs})
			return out.ToolCancel(ev.ToolCall.Name)
		}
		return nil
	}
	if t.Store != nil {
		user := protocol.Message{Role: protocol.RoleUser, Text: t.UserText}
		if _, err := t.Store.AppendMessage(&user, &sessions.MessageMeta{}); err != nil {
			finish(protocol.TopicTurnEnd, err.Error())
			return nil, err
		}
	}
	onStep := func(step Step) error {
		if step.Usage != nil {
			if t.Cost != nil {
				step.Usage.Cost = t.Cost(step.Usage)
			}
			if hasUsage(step.Usage) {
				// The step's final usage is authoritative: fold it into the
				// committed turn total and publish that committed state.
				lastContext = protocol.SessionContextTokens(*step.Usage)
				stepUsage = *step.Usage
				stepCost = step.Usage.Cost
				turnUsage = protocol.AddUsage(turnUsage, *step.Usage)
				stepUsage = protocol.Usage{}
				stepCost = nil
				streamedChars = 0
				publishUsage()
			}
			if t.Hooks.OnUsage != nil {
				t.Hooks.OnUsage(step.Usage, t.ContextWindow)
			}
		}
		if t.OnStep != nil {
			if err := t.OnStep(step); err != nil {
				return err
			}
		}
		if t.Store == nil {
			return nil
		}
		meta := sessions.MessageMeta{
			Model:      step.Model,
			StopReason: step.StopReason,
			Error:      step.Error,
			Usage:      step.Usage,
			ToolMs:     step.DurationMs,
		}
		if step.Message.Role == protocol.RoleAssistant {
			endReasoning()
			meta.ThinkingMs = thinkingMs
			thinkingMs = 0
		}
		if _, err := t.Store.AppendMessage(&step.Message, &meta); err != nil {
			return err
		}
		if err := t.Store.ClearPartial(); err != nil {
			return err
		}
		partial.Reset()
		return nil
	}
	var tools []ModelTool
	release := func() {}
	if t.Borrow != nil {
		tool, releaseTool, err := t.Borrow(ctx, out.Writer())
		if err != nil {
			finish(protocol.TopicTurnEnd, err.Error())
			return nil, err
		}
		release = releaseTool
		tools = []ModelTool{tool}
	}
	defer release()
	built := New(t.SessionID, &Options{
		ParentID:    t.ParentID,
		Tools:       tools,
		OnStep:      onStep,
		Steering:    t.Hooks.Steering,
		FollowUp:    t.Hooks.FollowUp,
		OnDelivered: t.Hooks.OnDelivered,
		Now:         t.Now,
	})
	if t.Hooks.OnAgent != nil {
		t.Hooks.OnAgent(built)
	}
	steps, err := built.Run(ctx, t.Stream, t.Request, onEvent)
	if err != nil {
		canceled := errors.Is(err, ErrCanceled) || errors.Is(err, context.Canceled)
		text := err.Error()
		if canceled {
			text = abortNotice
		}
		if t.Store != nil {
			level := sessions.NoticeError
			if canceled {
				level = sessions.NoticeWarn
			}
			if _, noticeErr := t.Store.AppendNotice(level, text); noticeErr != nil {
				finish(protocol.TopicTurnEnd, noticeErr.Error())
				return nil, err
			}
			if partial.Len() > 0 {
				_ = t.Store.ClearPartial()
			}
			_ = t.Store.SetLastTurnDuration(now().Sub(started).Milliseconds())
			publishCommitted()
		}
		if canceled {
			finish(protocol.TopicTurnCanceled, "canceled")
		} else {
			finish(protocol.TopicTurnEnd, err.Error())
		}
		if printed {
			_ = out.Newline()
		}
		return nil, err
	}
	if t.Store != nil {
		if err := t.Store.SetLastTurnDuration(now().Sub(started).Milliseconds()); err != nil {
			finish(protocol.TopicTurnEnd, err.Error())
			return nil, err
		}
		publishCommitted()
	}
	finish(protocol.TopicTurnEnd, "")
	return steps, nil
}

// hasUsage reports whether usage carries any token count or cost worth
// publishing.
func hasUsage(u *protocol.Usage) bool {
	if u == nil {
		return false
	}
	return u.Input != 0 || u.Output != 0 || u.CacheRead != 0 || u.CacheWrite != 0 || u.TotalTokens != 0 || u.Cost != nil
}
