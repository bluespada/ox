package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/schema/events/payload"
)

func testAgent(id string) *Agent {
	return &Agent{ID: agent.ID(id)}
}

func TestShouldReturnAgentWhenAddedByID(t *testing.T) {
	s := NewState(nil)
	a := testAgent("a1")

	s.AddAgent(a)

	if got := s.Agent("a1"); got != a {
		t.Fatalf("Agent(a1) = %v, want the added agent", got)
	}
}

func TestShouldReturnNilWhenAgentWasNeverAdded(t *testing.T) {
	s := NewState(nil)

	if got := s.Agent("missing"); got != nil {
		t.Fatalf("Agent(missing) = %v, want nil", got)
	}
}

func TestShouldDropAgentWhenRemovedByID(t *testing.T) {
	s := NewState(nil)
	s.AddAgent(testAgent("a1"))

	removed := s.RemoveAgent("a1")

	if !removed {
		t.Fatal("RemoveAgent(a1) = false, want true")
	}
	if got := s.Agent("a1"); got != nil {
		t.Fatalf("Agent(a1) after remove = %v, want nil", got)
	}
}

func TestShouldReportFalseWhenRemovingUnknownAgent(t *testing.T) {
	s := NewState(nil)

	if s.RemoveAgent("missing") {
		t.Fatal("RemoveAgent(missing) = true, want false")
	}
}

func TestShouldKeepRegistrationOrderWhenListingAgents(t *testing.T) {
	s := NewState(nil)
	s.AddAgent(testAgent("a1"))
	s.AddAgent(testAgent("a2"))
	s.AddAgent(testAgent("a3"))

	list := s.List()

	if len(list) != 3 || list[0].ID != "a1" || list[1].ID != "a2" || list[2].ID != "a3" {
		t.Fatalf("List() = %+v, want a1 a2 a3 in order", list)
	}
}

func TestShouldReplaceAgentWithoutDuplicatingWhenSameIDAdded(t *testing.T) {
	s := NewState(nil)
	s.AddAgent(testAgent("a1"))
	replacement := testAgent("a1")

	s.AddAgent(replacement)

	if got := s.Agent("a1"); got != replacement {
		t.Fatalf("Agent(a1) = %v, want the replacement", got)
	}
	if got := s.List(); len(got) != 1 {
		t.Fatalf("List() length = %d, want 1", len(got))
	}
}

type recordingListener struct {
	agentIDs []string
	names    []string
}

func (l *recordingListener) Deliver(agentID, name string, _ any) {
	l.agentIDs = append(l.agentIDs, agentID)
	l.names = append(l.names, name)
}

func TestShouldDeliverEventToListenerWhenAgentRegistered(t *testing.T) {
	s := NewState(nil)
	s.AddAgent(testAgent("a1"))
	l := &recordingListener{}
	s.AddListener(l)

	s.deliver("a1", "app.text_delta", "ev")

	if len(l.agentIDs) != 1 || l.agentIDs[0] != "a1" || l.names[0] != "app.text_delta" {
		t.Fatalf("delivered = %v %v, want one event for a1 named app.text_delta", l.agentIDs, l.names)
	}
}

func TestShouldNotDeliverEventWhenAgentWasRemoved(t *testing.T) {
	s := NewState(nil)
	s.AddAgent(testAgent("a1"))
	l := &recordingListener{}
	s.AddListener(l)
	s.RemoveAgent("a1")

	s.deliver("a1", "app.text_delta", "ev")

	if len(l.agentIDs) != 0 {
		t.Fatalf("delivered = %v, want nothing after the agent was removed", l.agentIDs)
	}
}

func TestShouldRegisterAndRemoveAgentsConcurrentlyWhenRace(t *testing.T) {
	s := NewState(nil)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := range 100 {
				id := "a" + string(rune('a'+i)) + string(rune('0'+j%10))
				s.AddAgent(testAgent(id))
				_ = s.Agent(id)
				_ = s.List()
				s.RemoveAgent(id)
			}
		}(i)
	}
	wg.Wait()
	if got := s.List(); len(got) != 0 {
		t.Fatalf("List() = %d agents, want 0 after every remover ran", len(got))
	}
}

func TestShouldDeliverToBusWhenLocalListenerSeesTurnEvent(t *testing.T) {
	b, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatalf("bus.New() error = %v", err)
	}
	t.Cleanup(func() { _ = b.Shutdown(context.Background()) })
	l := localListener{bus: b}
	got := make(chan string, 1)
	if err := b.On("app.text_delta", func(_ context.Context, ev payload.TurnEvent) { got <- ev.Text }); err != nil {
		t.Fatalf("On() error = %v", err)
	}

	l.Deliver("a1", "app.text_delta", payload.TurnEvent{Type: "app.text_delta", Text: "hi"})

	select {
	case text := <-got:
		if text != "hi" {
			t.Fatalf("bus handler got %q, want hi", text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("bus handler never received the event")
	}
}

func TestShouldIgnoreListenerEventWhenBusIsNil(t *testing.T) {
	l := localListener{}

	l.Deliver("a1", "app.text_delta", payload.TurnEvent{Type: "app.text_delta"})
}
