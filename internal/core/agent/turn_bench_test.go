package agent

import (
	"context"
	"io"
	"testing"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
)

func benchTurn(stream StreamFunc) Turn {
	return Turn{
		AgentID: "bench",
		Request: turnRequest(),
		Stream:  stream,
		Emit:    func(payload.TurnEvent) {},
	}
}

func statelessStream() StreamFunc {
	return func(context.Context, *transport.Request) (transport.Stream, error) {
		return &fakeStream{events: []transport.Event{
			{Type: events.EventTextDelta, Delta: "hello"},
			doneMessage(&transport.AssistantMessage{Text: "hello", StopReason: transport.StopReasonStop}),
		}}, nil
	}
}

func BenchmarkRunTurn(b *testing.B) {
	turn := benchTurn(statelessStream())
	b.ReportAllocs()
	for b.Loop() {
		if _, err := RunTurn(context.Background(), turn, nil); err != nil {
			b.Fatalf("RunTurn() error = %v", err)
		}
	}
}

func BenchmarkRunTurnWithOutput(b *testing.B) {
	turn := benchTurn(statelessStream())
	b.ReportAllocs()
	for b.Loop() {
		if _, err := RunTurn(context.Background(), turn, &discardOutput{writer: io.Discard}); err != nil {
			b.Fatalf("RunTurn() error = %v", err)
		}
	}
}

func BenchmarkLineOutputText(b *testing.B) {
	out := NewLineOutput(discardTerm{}, io.Discard)
	b.ReportAllocs()
	for b.Loop() {
		_ = out.Text("hello")
	}
}

type discardOutput struct{ writer io.Writer }

func (o *discardOutput) Text(string) error                    { return nil }
func (o *discardOutput) Newline() error                       { return nil }
func (o *discardOutput) ToolStart(string, string) error       { return nil }
func (o *discardOutput) ToolEnd(string, string, string) error { return nil }
func (o *discardOutput) ToolCancel(string) error              { return nil }
func (o *discardOutput) Writer() io.Writer                    { return o.writer }

type discardTerm struct{}

func (discardTerm) Write(string) error     { return nil }
func (discardTerm) WriteLine(string) error { return nil }
