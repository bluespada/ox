package agent

import (
	"errors"
	"strings"

	"github.com/bluespada/ox/internal/protocol"
)

// Action is what the caller must do after Apply, on the owner goroutine.
type Action interface{ isAction() }

// StartTurn runs the turn for Prompt.
type StartTurn struct{ Prompt string }

// StopTurn stops the running turn.
type StopTurn struct{}

// Emit publishes a queue lifecycle event.
type Emit struct {
	Name  protocol.Topic
	Event QueueEvent
}

// NotifyKind names one Observer callback.
type NotifyKind string

// Observer notification kinds.
const (
	NotifySubmitted    NotifyKind = "submitted"
	NotifyEnqueued     NotifyKind = "enqueued"
	NotifyDelivered    NotifyKind = "delivered"
	NotifyNoted        NotifyKind = "noted"
	NotifyQueueCleared NotifyKind = "queue-cleared"
)

// Notify calls one Observer method.
type Notify struct {
	Kind NotifyKind
	Text string
	Mode string
}

// DraftAppend appends text to the composer draft.
type DraftAppend struct{ Text string }

// ObserveUsage reports a response's usage and context window.
type ObserveUsage struct {
	Usage         *protocol.Usage
	ContextWindow int
}

// CompleteCancel closes the cancel caller's wait channel.
type CompleteCancel struct{ Done chan struct{} }

func (CompleteCancel) isAction() {}

func (StartTurn) isAction()    {}
func (StopTurn) isAction()     {}
func (Emit) isAction()         {}
func (Notify) isAction()       {}
func (DraftAppend) isAction()  {}
func (ObserveUsage) isAction() {}

// Apply is the pure state machine: it mutates s and returns the follow-up
// actions for the caller to run, in order. It never blocks.
func Apply(s *State, msg Message) []Action {
	switch m := msg.(type) {
	case SubmitMsg:
		return applySubmit(s, m)
	case EnqueueMsg:
		return applyEnqueue(s, m)
	case CancelMsg:
		return applyCancel(s, m)
	case DeliveredMsg:
		s.Queue.Delivered(m.Text)
		return []Action{
			Notify{Kind: NotifyDelivered, Text: m.Text},
			Emit{Name: protocol.TopicQueueDelivered, Event: QueueEvent{Text: m.Text, Mode: m.Mode}},
		}
	case StepDoneMsg:
		if m.Entry != (Entry{}) {
			s.Entries = append(s.Entries, m.Entry)
		}
		return nil
	case TurnEndMsg:
		return applyTurnEnd(s, m)
	case UsageMsg:
		if m.Usage != nil {
			s.Usage = *m.Usage
			s.TurnUsage = protocol.AddUsage(s.TurnUsage, *m.Usage)
		}
		s.ContextUsed = m.ContextWindow
		return []Action{ObserveUsage{Usage: m.Usage, ContextWindow: m.ContextWindow}}
	case CompactionStartMsg:
		s.Compaction.Running = true
		return nil
	case CompactionResultMsg:
		s.Compaction.Running = false
		s.Compaction.FailedAt = 0
		s.Compaction.Cycles++
		return nil
	case CompactionFailedMsg:
		s.Compaction.Running = false
		if m.Reason == ReasonThreshold {
			s.Compaction.FailedAt = m.Tokens
		}
		return nil
	case SetModelMsg:
		s.Model = m.Ref
		return nil
	case SetEffortMsg:
		s.Effort = m.Level
		return nil
	case ResumeMsg:
		s.SessionID = m.SessionID
		return nil
	case NewSessionMsg:
		s.SessionID = ""
		s.Entries = nil
		return nil
	case FlushMsg:
		items := s.Queue.Flush()
		text := joinOrdered(items)
		var actions []Action
		if len(items) > 0 {
			actions = append(actions, Notify{Kind: NotifyQueueCleared}, Emit{Name: protocol.TopicQueueCleared})
		}
		m.Reply <- flushedQueue{Text: text, OK: len(items) > 0}
		return actions
	case ShutdownMsg:
		return nil
	}
	return nil
}

func queueRejectionReason(err error) string {
	switch {
	case errors.Is(err, ErrMessageTooLarge):
		return "message is too large to queue"
	case errors.Is(err, ErrQueueFull):
		return "queue is full"
	default:
		return "could not queue message"
	}
}

func joinOrdered(items []OrderedItem) string {
	texts := make([]string, 0, len(items))
	for _, item := range items {
		texts = append(texts, item.Text)
	}
	return strings.Join(texts, "\n")
}

func applySubmit(s *State, m SubmitMsg) []Action {
	actions := []Action{Emit{Name: protocol.TopicInputSubmit, Event: QueueEvent{Text: m.Prompt, Mode: ModeSteer}}}
	if s.Status == StatusIdle && m.Allowed {
		s.Status = StatusBusy
		s.TurnUsage = protocol.Usage{}
		return append(actions, Notify{Kind: NotifySubmitted, Text: m.Prompt}, StartTurn{Prompt: m.Prompt})
	}
	return append(actions, applyEnqueue(s, EnqueueMsg{Text: m.Prompt, Mode: ModeSteer})...)
}

func applyEnqueue(s *State, m EnqueueMsg) []Action {
	mode := m.Mode
	if mode != ModeFollowUp {
		mode = ModeSteer
	}
	if err := s.Queue.Enqueue(m.Text, mode); err != nil {
		reason := queueRejectionReason(err)
		return []Action{
			Notify{Kind: NotifyNoted, Text: reason},
			Emit{Name: protocol.TopicQueueDropped, Event: QueueEvent{Text: m.Text, Mode: mode, Reason: reason}},
		}
	}
	return []Action{
		Notify{Kind: NotifyEnqueued, Text: m.Text, Mode: mode},
		Emit{Name: protocol.TopicQueueEnqueued, Event: QueueEvent{Text: m.Text, Mode: mode}},
	}
}

func applyCancel(s *State, m CancelMsg) []Action {
	items := s.Queue.Flush()
	actions := []Action{StopTurn{}}
	if len(items) > 0 {
		actions = append(actions,
			DraftAppend{Text: joinOrdered(items)},
			Notify{Kind: NotifyQueueCleared},
			Emit{Name: protocol.TopicQueueCleared},
		)
	}
	if m.Done != nil {
		actions = append(actions, CompleteCancel{Done: m.Done})
	}
	return actions
}

func applyTurnEnd(s *State, m TurnEndMsg) []Action {
	if m.Err != nil {
		items := s.Queue.Flush()
		s.Status = StatusIdle
		if len(items) == 0 {
			return nil
		}
		return []Action{
			DraftAppend{Text: joinOrdered(items)},
			Notify{Kind: NotifyQueueCleared},
			Emit{Name: protocol.TopicQueueCleared},
		}
	}
	next, ok := s.Queue.PopNext()
	if !ok {
		s.Status = StatusIdle
		return nil
	}
	return []Action{
		Notify{Kind: NotifyDelivered, Text: next.Text},
		Emit{Name: protocol.TopicQueueDelivered, Event: QueueEvent{Text: next.Text, Mode: next.Mode}},
		StartTurn{Prompt: next.Text},
	}
}
