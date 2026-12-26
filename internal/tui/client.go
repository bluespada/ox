package tui

import (
	"context"
	"sync"
	"time"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/tui/components/threads"
)

const (
	reconnectInitial = 200 * time.Millisecond
	reconnectMax     = 5 * time.Second
)

// clientState guards the live client pointer and the last sequence seen on
// each channel so a reconnect resumes where the stream stopped.
type clientState struct {
	mu     sync.Mutex
	client *transport.Client
	seqs   map[protocol.Channel]uint64
}

func (a *App) currentClient() *transport.Client {
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	return a.conn.client
}

func (a *App) setClient(client *transport.Client) {
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	a.conn.client = client
}

// dropClient closes client when it is still the live one and clears the slot
// so the watcher dials a fresh connection.
func (a *App) dropClient(client *transport.Client) {
	a.conn.mu.Lock()
	live := a.conn.client
	if live == client {
		a.conn.client = nil
	}
	a.conn.mu.Unlock()
	if live == client && live != nil {
		_ = live.Close()
	}
}

func (a *App) closeClient() {
	if client := a.currentClient(); client != nil {
		a.dropClient(client)
	}
}

func (a *App) lastSeq(channel protocol.Channel) uint64 {
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	return a.conn.seqs[channel]
}

func (a *App) noteSeq(ev protocol.Envelope) {
	if ev.Seq == 0 {
		return
	}
	a.conn.mu.Lock()
	defer a.conn.mu.Unlock()
	if a.conn.seqs == nil {
		a.conn.seqs = map[protocol.Channel]uint64{}
	}
	if ev.Seq > a.conn.seqs[ev.Channel] {
		a.conn.seqs[ev.Channel] = ev.Seq
	}
}

// subscribe starts the event watcher until ctx ends.
func (a *App) subscribe(ctx context.Context) {
	if a.currentClient() == nil && a.dial == nil {
		return
	}
	go a.watch(ctx)
}

// watch keeps one live subscription to the agent channel. When the stream
// ends it closes the client, dials again, and resubscribes from the last
// sequence, backing off between failed attempts.
func (a *App) watch(ctx context.Context) {
	backoff := reconnectInitial
	reported := false
	for ctx.Err() == nil {
		client := a.currentClient()
		if client == nil {
			next, err := a.dialClient(ctx)
			if err != nil {
				if !reported {
					a.Threads.AppendError("daemon unreachable: " + err.Error())
					reported = true
				}
				if !waitBackoff(ctx, &backoff) {
					return
				}
				continue
			}
			client = next
		}
		req := protocol.SubscribeRequest{Channel: protocol.ChannelAgent, FromSeq: a.lastSeq(protocol.ChannelAgent)}
		sub, err := client.Subscribe(ctx, req)
		if err != nil {
			a.dropClient(client)
			if !waitBackoff(ctx, &backoff) {
				return
			}
			continue
		}
		backoff = reconnectInitial
		reported = false
		for ev := range sub.C {
			a.noteSeq(ev)
			a.handleEnvelope(ev)
		}
		sub.Cancel()
		if ctx.Err() != nil {
			return
		}
		a.dropClient(client)
		if !waitBackoff(ctx, &backoff) {
			return
		}
	}
}

func (a *App) dialClient(ctx context.Context) (*transport.Client, error) {
	dial := a.redial
	if dial == nil {
		dial = a.dial
	}
	if dial == nil {
		return nil, context.Canceled
	}
	client, err := dial(ctx)
	if err != nil {
		return nil, err
	}
	a.setClient(client)
	return client, nil
}

func waitBackoff(ctx context.Context, backoff *time.Duration) bool {
	timer := time.NewTimer(*backoff)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
	}
	*backoff *= 2
	if *backoff > reconnectMax {
		*backoff = reconnectMax
	}
	return true
}

func (a *App) handleEnvelope(ev protocol.Envelope) {
	var tev protocol.TurnEvent
	if err := ev.Decode(&tev); err != nil {
		return
	}
	topic := tev.Topic
	if topic == "" {
		topic = ev.Topic
	}
	switch topic {
	case protocol.TopicTurnStart:
		a.Threads.Append(threads.Item{Kind: threads.KindUser, Text: tev.Text})
	case protocol.TopicTextDelta:
		a.Threads.AppendText(tev.Text)
	case protocol.TopicToolCallStart:
		a.Threads.StartTool(tev.Name, string(tev.Arguments))
	case protocol.TopicToolCallEnd:
		a.Threads.FinishTool(tev.Name, tev.Result, tev.Error)
	case protocol.TopicTurnEnd:
		if tev.Error != "" {
			a.Threads.AppendError(tev.Error)
		}
	case protocol.TopicTurnCanceled:
		if tev.Error != "" {
			a.Threads.AppendError(tev.Error)
		}
	case protocol.TopicError:
		a.Threads.AppendError(tev.Error)
	}
}

// submit sends the prompt over the unary Actions RPC. A connected client does
// not append the row itself: the daemon broadcasts TopicTurnStart to every
// subscriber, so each screen shows the same user transcript. Without a
// connection the row is recorded locally so the UI still works offline.
func (a *App) submit(text string) {
	if a.currentClient() == nil && a.dial == nil {
		a.Threads.Append(threads.Item{Kind: threads.KindUser, Text: text})
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		client := a.currentClient()
		if client == nil {
			a.Threads.AppendError("not connected to daemon")
			return
		}
		if _, err := client.SubmitInput(ctx, "", "", text); err != nil {
			a.Threads.AppendError(err.Error())
		}
	}()
}
