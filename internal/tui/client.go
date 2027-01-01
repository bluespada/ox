package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/tui/commands"
	"github.com/bluespada/ox/internal/tui/components/indicators"
	"github.com/bluespada/ox/internal/tui/components/threads"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

const (
	reconnectInitial = 200 * time.Millisecond
	reconnectMax     = 5 * time.Second
)

// lockAttach takes the attach token so the watcher and a submit retry never
// acquire an agent at the same time.
func (a *App) lockAttach() func() {
	<-a.attachToken
	return func() { a.attachToken <- struct{}{} }
}

func (a *App) sessionID() string { return a.conn.Get().Session }

// noteSession records the session an event envelope names, so the screen
// stays bound to the session the server reports.
func (a *App) noteSession(id string) {
	if id == "" || a.sessionID() == id {
		return
	}
	a.conn.Update(func(s *tuistate.ClientState) { s.Session = id })
}

func (a *App) setSessionRef(ref protocol.AgentRef) {
	a.conn.Update(func(s *tuistate.ClientState) { s.Session = ref.SessionID })
}

// setSeq moves the channel's resume point, discarding channel history at or
// before seq.
func (a *App) setSeq(channel protocol.Channel, seq uint64) {
	a.conn.Update(func(s *tuistate.ClientState) { s.Seqs.Set(channel, seq) })
}

// acquireAgent asks the server for an agent: a new one by default, the live
// one already bound to this screen's session after a reconnect, or the latest
// session when the run was started with --resume.
func (a *App) acquireAgent(ctx context.Context) error {
	client := a.currentClient()
	if client == nil {
		return nil
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// A reconnect keeps the bound session; --resume only applies to the
	// initial acquisition and requires an explicit session ID.
	session := a.sessionID()
	resume := false
	if session == "" && !a.noSession {
		session = a.resumeID
		resume = session != ""
	}
	ref, err := client.NewAgent(callCtx, "", session, tuistate.UI.Get().CWD, resume, a.noSession)
	if err != nil {
		return err
	}
	a.setSessionRef(ref)
	a.setSeq(protocol.ChannelAgent, ref.Seq)
	a.refreshSkills(ref.SessionID)
	a.refreshModels(ref.SessionID)
	a.applyRefSelection(ref)
	a.applyInitialSelection(callCtx, client, ref.SessionID)
	return nil
}

// applyRefSelection shows the session's saved model and effort carried by the
// agent reference. An empty pair means the session never chose a selection and
// keeps the configured default the screen already shows.
func (a *App) applyRefSelection(ref protocol.AgentRef) {
	if ref.Model == "" && ref.Effort == "" {
		return
	}
	a.setSelection(protocol.ModelPayload{Model: ref.Model, Effort: ref.Effort})
}

// resetSelection clears the displayed model and effort to the configured
// defaults. A resumed session without a saved selection showed the previous
// session's choice otherwise.
func (a *App) resetSelection() {
	model, effort := "", ""
	if a.Config != nil && a.Config.Settings != nil {
		model = a.Config.Settings.DefaultModel
		effort = a.Config.Settings.DefaultEffort
	}
	a.setSelection(protocol.ModelPayload{Model: model, Effort: effort})
}

// applyInitialSelection sends the CLI --model and --effort selection once
// through the SetModel action, the same path /model and /effort use.
func (a *App) applyInitialSelection(ctx context.Context, client *transport.Client, sessionID string) {
	if a.selectionSent || (a.initialModel == "" && a.initialEffort == "") {
		return
	}
	a.selectionSent = true
	selection, err := client.SetModel(ctx, sessionID, a.initialModel, a.initialEffort)
	if err != nil {
		a.Threads.AppendError(err.Error())
		return
	}
	a.setSelection(selection)
}

// setSelection updates the displayed model and effort after the server
// resolved a selection.
func (a *App) setSelection(selection protocol.ModelPayload) {
	tuistate.UI.Update(func(s *tuistate.UIState) {
		s.Model = selection.Model
		s.Effort = selection.Effort
	})
	a.syncContextWindow()
	a.requestEfforts()
}

// attach makes sure the connected client has a live agent. The agent kept
// across a reconnect is reused while the server still holds it, which keeps
// the channel resume point so the hub replays what the client missed. When the
// agent is gone (the daemon restarted or swept it idle) the bound session is
// acquired again and its stored transcript replaces the screen rows.
func (a *App) attach(ctx context.Context) error {
	unlock := a.lockAttach()
	defer unlock()
	if id := a.sessionID(); id != "" && a.sessionAlive(ctx, id) {
		a.refreshSkills(id)
		a.refreshModels(id)
		a.requestEfforts()
		return nil
	}
	if err := a.acquireAgent(ctx); err != nil {
		return err
	}
	// The old agent's turn died with it; clear its indicator so the next turn
	// starts from zero instead of showing the previous turn's tokens.
	indicators.Stop()
	if err := a.replay(ctx); err != nil {
		a.Threads.AppendError("transcript: " + err.Error())
	}
	return nil
}

// sessionAlive reports whether the server still holds the live agent for the
// session. Transcript is the probe: it fails when the pool no longer knows the
// session ID.
func (a *App) sessionAlive(ctx context.Context, id string) bool {
	client := a.currentClient()
	if client == nil {
		return false
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := client.Transcript(callCtx, id)
	return err == nil
}

// replay loads the agent's stored transcript into the threads pane so a
// resumed session shows its earlier turns before live events arrive. An empty
// transcript leaves the rows alone: a fresh agent has nothing stored, and the
// screen keeps whatever the user already saw. A running turn in the view
// restores the indicator that the missed live events would have built.
func (a *App) replay(ctx context.Context) error {
	client := a.currentClient()
	if client == nil {
		return nil
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	view, err := client.Transcript(callCtx, a.sessionID())
	if err != nil {
		return err
	}
	if len(view.Items) > 0 {
		a.Threads.SetItems(transcriptItems(view.Items))
	}
	a.applyTurn(view.Turn)
	a.applyCompaction(view.Compaction)
	tuistate.Queue.Set(tuistate.QueueState{Items: view.Queue})
	if view.Usage != (protocol.UsageState{}) {
		tuistate.SetUsage(view.Usage)
		if view.Usage.CWD != "" {
			tuistate.UI.Update(func(s *tuistate.UIState) { s.CWD = view.Usage.CWD })
		}
	}
	return nil
}

// applyTurn restores the indicator for a turn the session is still running, or
// hides it when the replayed session is idle. A running compaction owns the
// indicator and is restored separately by applyCompaction.
func (a *App) applyTurn(turn *protocol.TurnStatus) {
	if turn == nil {
		indicators.Stop()
		return
	}
	indicators.Restore(turn.Status, turn.StartedMs)
	tuistate.Usage.Update(func(s *protocol.UsageState) {
		s.Turn = protocol.Usage{Input: turn.Input, Output: turn.Output}
	})
}

// applyCompaction restores the indicator for a compaction the session is
// still running. It runs after applyTurn so a running compaction wins the
// indicator row over the turn that is paused behind it.
func (a *App) applyCompaction(compaction *protocol.CompactionStatus) {
	if compaction == nil {
		return
	}
	indicators.RestoreCompaction(compaction.Reason, compaction.StartedMs)
}

func transcriptItems(rows []protocol.TranscriptItem) []threads.Item {
	items := make([]threads.Item, 0, len(rows))
	for _, row := range rows {
		kind := threads.KindAssistant
		switch row.Kind {
		case protocol.TranscriptUser:
			kind = threads.KindUser
		case protocol.TranscriptReasoning:
			kind = threads.KindReasoning
		case protocol.TranscriptTool:
			kind = threads.KindTool
		case protocol.TranscriptNotice:
			kind = threads.KindNotice
		case protocol.TranscriptCompaction:
			kind = threads.KindCompaction
		}
		item := threads.Item{Kind: kind, Name: row.Name, Text: row.Text, Args: row.Args, TokensBefore: row.TokensBefore, TokensAfter: row.TokensAfter}
		if kind == threads.KindReasoning {
			item.DurationMs = row.ThinkingMs
		}
		if kind == threads.KindTool {
			item.DurationMs = row.ToolMs
		}
		if kind == threads.KindNotice {
			item.Level = noticeLevel(row.Level)
		}
		items = append(items, item)
	}
	return items
}

// noticeLevel maps a protocol notice level to the transcript row tone.
func noticeLevel(level string) threads.NoticeKind {
	switch level {
	case protocol.NoticeWarn:
		return threads.NoticeWarn
	case protocol.NoticeError:
		return threads.NoticeError
	default:
		return threads.NoticeInfo
	}
}

func (a *App) currentClient() *transport.Client {
	return a.conn.Get().Client
}

func (a *App) setClient(client *transport.Client) {
	a.conn.Update(func(s *tuistate.ClientState) { s.Client = client })
}

// dropClient closes client when it is still the live one and clears the slot
// so the watcher dials a fresh connection.
func (a *App) dropClient(client *transport.Client) {
	dropped := false
	a.conn.Update(func(s *tuistate.ClientState) {
		if s.Client == client {
			s.Client = nil
			dropped = true
		}
	})
	if dropped && client != nil {
		_ = client.Close()
	}
}

func (a *App) closeClient() {
	if client := a.currentClient(); client != nil {
		a.dropClient(client)
	}
}

func (a *App) lastSeq(channel protocol.Channel) uint64 {
	return a.conn.Get().Seqs.At(channel)
}

func (a *App) noteSeq(ev *protocol.Envelope) {
	if ev.Seq == 0 {
		return
	}
	a.conn.Update(func(s *tuistate.ClientState) {
		if ev.Seq > s.Seqs.At(ev.Channel) {
			s.Seqs.Set(ev.Channel, ev.Seq)
		}
	})
}

// subscribe starts the event watcher until ctx ends.
func (a *App) subscribe(ctx context.Context) {
	if a.currentClient() == nil && a.dial == nil {
		return
	}
	go a.watch(ctx)
}

// watch keeps one live subscription to the agent channel. When the stream
// ends it closes the client, dials again, reattaches the agent (re-acquiring
// its session when the server no longer has it), and resubscribes from the
// last sequence, backing off between failed attempts. The outage itself is
// silent in the transcript (a daemon restart is expected and error rows
// would never clear), but the indicator row shows "Reconnecting to daemon"
// with the elapsed outage while the watcher is down, so the screen never
// looks frozen. The row clears on the next successful subscribe.
func (a *App) watch(ctx context.Context) {
	backoff := reconnectInitial
	for ctx.Err() == nil {
		client := a.currentClient()
		if client == nil {
			next, err := a.dialClient(ctx)
			if err != nil {
				indicators.Reconnect()
				if !waitBackoff(ctx, &backoff) {
					indicators.StopReconnect()
					return
				}
				continue
			}
			client = next
		}
		if err := a.attach(ctx); err != nil {
			a.dropClient(client)
			indicators.Reconnect()
			if !waitBackoff(ctx, &backoff) {
				indicators.StopReconnect()
				return
			}
			continue
		}
		req := protocol.SubscribeRequest{Channel: protocol.ChannelAgent, SessionID: a.sessionID(), FromSeq: a.lastSeq(protocol.ChannelAgent)}
		sub, err := client.Subscribe(ctx, req)
		if err != nil {
			a.dropClient(client)
			indicators.Reconnect()
			if !waitBackoff(ctx, &backoff) {
				indicators.StopReconnect()
				return
			}
			continue
		}
		indicators.StopReconnect()
		backoff = reconnectInitial
		restarted := false
	events:
		for {
			select {
			case <-ctx.Done():
				sub.Cancel()
				return
			case <-a.restart:
				restarted = true
				break events
			case ev, ok := <-sub.C:
				if !ok {
					break events
				}
				a.noteSeq(&ev)
				a.handleEnvelope(&ev)
			}
		}
		sub.Cancel()
		if ctx.Err() != nil {
			return
		}
		if restarted {
			continue
		}
		a.dropClient(client)
		indicators.Reconnect()
		if !waitBackoff(ctx, &backoff) {
			indicators.StopReconnect()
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

func (a *App) handleEnvelope(ev *protocol.Envelope) {
	a.noteSession(ev.SessionID)
	if ev.Topic == protocol.TopicModelChanged {
		var selection protocol.ModelPayload
		if err := ev.Decode(&selection); err == nil {
			a.setSelection(selection)
		}
		return
	}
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
		a.Threads.StartTurn(tev.Text)
		indicators.Start()
	case protocol.TopicUserMessage:
		a.Threads.Append(threads.Item{Kind: threads.KindUser, Text: tev.Text})
	case protocol.TopicReasoningDelta:
		a.Threads.AppendReasoning(tev.Text)
		indicators.SetStatus(tuistate.StatusReasoning)
	case protocol.TopicTextDelta:
		a.Threads.AppendText(tev.Text)
	case protocol.TopicToolCallStart:
		a.Threads.StartTool(tev.Name, string(tev.Arguments))
		indicators.SetStatus(protocol.ToolStatus(tev.Name, tev.Arguments))
	case protocol.TopicToolCallEnd:
		a.Threads.FinishTool(tev.Name, tev.Result, tev.Error, tev.DurationMs)
	case protocol.TopicToolCallCanceled:
		a.Threads.CancelTool(tev.Name)
	case protocol.TopicToolStart:
		a.Threads.StartCall(tev.Name, string(tev.Arguments))
	case protocol.TopicToolEnd, protocol.TopicToolError:
		a.Threads.FinishCall(tev.Name, tev.Result, tev.Error, tev.DurationMs)
	case protocol.TopicToolCanceled:
		a.Threads.CancelCall(tev.Name)
	case protocol.TopicUsage:
		if tev.UsageState != nil {
			next := *tev.UsageState
			if next.CWD == "" {
				// A snapshot without a directory keeps the last known one so a
				// usage tick never blanks the top row.
				next.CWD = tuistate.Usage.Get().CWD
			} else {
				tuistate.UI.Update(func(s *tuistate.UIState) { s.CWD = next.CWD })
			}
			tuistate.SetUsage(next)
		}
	case protocol.TopicTurnEnd:
		a.Threads.FinishReasoning()
		a.Threads.Commit()
		if tev.Error != "" {
			a.Threads.AppendError(tev.Error)
		}
		indicators.Stop()
	case protocol.TopicTurnCanceled:
		a.Threads.FinishReasoning()
		a.Threads.Commit()
		a.Threads.Notify(threads.NoticeWarn, "aborted")
		indicators.Stop()
	case protocol.TopicCompactionStart:
		var payload protocol.CompactionPayload
		if err := ev.Decode(&payload); err == nil {
			indicators.StartCompaction(payload.Reason)
		}
	case protocol.TopicCompactionResult:
		var payload protocol.CompactionPayload
		if err := ev.Decode(&payload); err == nil {
			a.Threads.Compact(payload.DropRows, int64(payload.TokensBefore), int64(payload.TokensAfter), payload.Summary)
		}
	case protocol.TopicCompactionError:
		var payload protocol.CompactionPayload
		if err := ev.Decode(&payload); err == nil && payload.Error != "" {
			if payload.Aborted {
				a.Threads.Notify(threads.NoticeWarn, "aborted")
			} else {
				a.Threads.AppendError("compaction: " + payload.Error)
			}
		}
	case protocol.TopicCompactionEnd:
		indicators.StopCompaction()
	case protocol.TopicQueueState:
		if tev.Queue != nil {
			tuistate.Queue.Set(tuistate.QueueState{Items: append([]string(nil), tev.Queue.Items...)})
		}
	case protocol.TopicError:
		a.Threads.AppendError(tev.Error)
	case protocol.TopicReload:
		a.refreshSkills(a.sessionID())
		a.refreshModels(a.sessionID())
		a.efforts.Set(effortState{})
		a.requestEfforts()
	}
}

// submit sends the prompt over the unary Actions RPC. A connected client does
// not append the row itself: the daemon broadcasts TopicTurnStart to every
// subscriber, so each screen shows the same user transcript. Without a
// connection the row is recorded locally so the UI still works offline.
func (a *App) submit(text string) {
	if st := tuistate.MCP.Get(); st.TokenFor != "" {
		server := st.TokenFor
		tuistate.MCP.Update(func(s *tuistate.MCPState) { s.TokenFor = "" })
		if a.Composer != nil {
			a.Composer.Obscure = false
			a.Composer.Placeholder = "Message ox"
		}
		if text == "" {
			a.Threads.AppendError("mcp " + server + ": empty token")
			return
		}
		a.mcpActionToken(server, text)
		return
	}
	if invocation, ok := commands.Lookup(text); ok {
		a.execCommand(invocation.Command.Topic, invocation.Args)
		return
	}
	if a.currentClient() == nil && a.dial == nil {
		a.Threads.Append(threads.Item{Kind: threads.KindUser, Text: text})
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.send(ctx, text); err != nil {
			a.Threads.AppendError(err.Error())
		}
	}()
}

// execCommand runs a slash command in this client. Commands are local to the
// screen that issued them, so they never travel over the transport except
// /model and /effort, which call the SetModel action the CLI flags also use.
func (a *App) execCommand(topic protocol.Topic, args string) {
	switch topic {
	case protocol.TopicClientExit:
		ranch.Quit()
	case protocol.TopicSessionNew:
		a.newAgent()
	case protocol.TopicReload:
		a.reload()
	case protocol.TopicModelSet:
		a.changeSelection(args, "", "usage: /model <provider>/<model>")
	case protocol.TopicEffortSet:
		a.changeSelection("", args, "usage: /effort <level>")
	case protocol.TopicCompact:
		a.compact(args)
	case protocol.TopicSessionsPicker:
		a.openResume(args)
	case protocol.TopicMCPPicker:
		a.openMCP(args)
	}
}

// compact asks the server to compact the session's context through the
// Compact action. The lifecycle events arrive on the agent channel, so the
// indicator and the transcript update the same way for a command from any
// client.
func (a *App) compact(instructions string) {
	client := a.currentClient()
	if client == nil {
		a.Threads.AppendError("not connected to daemon")
		return
	}
	sessionID := a.sessionID()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if _, err := client.Compact(ctx, sessionID, strings.TrimSpace(instructions)); err != nil {
			// A canceled compaction is reported by the compaction error event
			// as an aborted notice, so only real failures belong here.
			if !strings.Contains(err.Error(), "context canceled") {
				a.Threads.AppendError(err.Error())
			}
		}
	}()
}

// changeSelection sends a model or effort change through the SetModel action,
// the same path the CLI flags use. The field the command does not name keeps
// the screen's current selection.
func (a *App) changeSelection(model, effort, usage string) {
	model, effort = strings.TrimSpace(model), strings.TrimSpace(effort)
	if model == "" && effort == "" {
		a.Threads.AppendError(usage)
		return
	}
	client := a.currentClient()
	if client == nil {
		a.Threads.AppendError("not connected to daemon")
		return
	}
	current := tuistate.UI.Get()
	if model == "" {
		model = current.Model
	}
	if effort == "" {
		effort = current.Effort
	}
	sessionID := a.sessionID()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		selection, err := client.SetModel(ctx, sessionID, model, effort)
		if err != nil {
			a.Threads.AppendError(err.Error())
			return
		}
		a.setSelection(selection)
	}()
}

// reload asks the server to rebuild every agent's prompt snapshot from disk.
// The daemon publishes the reload topic on each agent channel once the swap is
// done, so every attached screen sees that derived resources changed.
func (a *App) reload() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		client := a.currentClient()
		if client == nil {
			a.Threads.AppendError("not connected to daemon")
			return
		}
		if _, err := client.Reload(ctx); err != nil {
			a.Threads.AppendError(err.Error())
		}
	}()
}

// cancelTurn asks the server to stop the bound session's running turn. The
// server ends the turn with TopicTurnCanceled, which stops the indicator on
// every attached screen. While a pane is open it owns Escape, so the Esc
// that closes the pane must never cancel the turn: refuse here, at the send
// site, whatever path reached cancelTurn.
func (a *App) cancelTurn() {
	if v := tuistate.View.Get(); v.PaneOpen || (v.PaneClosedMs != 0 && time.Now().UnixMilli()-v.PaneClosedMs < escGracePeriod.Milliseconds()) {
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
		if err := client.Cancel(ctx, a.sessionID()); err != nil {
			a.Threads.AppendError(err.Error())
		}
	}()
}

// newAgent asks the server for a fresh agent, clears the transcript, and
// restarts the watcher on the new agent channel.
func (a *App) newAgent() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.startNewAgent(ctx); err != nil {
			a.Threads.AppendError(err.Error())
		}
	}()
}

func (a *App) startNewAgent(ctx context.Context) error {
	return a.startAgent(ctx, "", false)
}

// startAgent switches the screen to session sessionID: a fresh agent when
// sessionID is empty, otherwise the stored session reopened when resume is
// set or when the screen is reattaching. A resumed session replays its stored
// transcript; a fresh one clears the screen.
func (a *App) startAgent(ctx context.Context, sessionID string, resume bool) error {
	unlock := a.lockAttach()
	defer unlock()
	client := a.currentClient()
	if client == nil {
		if a.dial == nil {
			a.Threads.SetItems(nil)
			return nil
		}
		return errors.New("not connected to daemon")
	}
	ref, err := client.NewAgent(ctx, "", sessionID, tuistate.UI.Get().CWD, resume, a.noSession)
	if err != nil {
		return err
	}
	a.conn.Update(func(s *tuistate.ClientState) {
		s.Session = ref.SessionID
		s.Seqs = tuistate.Seqs{Agent: ref.Seq}
	})
	a.clearSkills()
	a.clearMentions()
	a.clearModels()
	a.refreshSkills(ref.SessionID)
	a.refreshModels(ref.SessionID)
	a.Threads.SetItems(nil)
	if resume && ref.Model == "" && ref.Effort == "" {
		a.resetSelection()
	} else {
		a.applyRefSelection(ref)
	}
	// The old session's indicator, usage, and queue belong to it; clear them
	// before a resumed transcript replays its own state on top.
	indicators.Stop()
	tuistate.SetUsage(protocol.UsageState{})
	tuistate.Queue.Set(tuistate.QueueState{})
	if resume {
		if err := a.replay(ctx); err != nil {
			a.Threads.AppendError("transcript: " + err.Error())
		}
	} else if err := a.applyNewSessionSelection(ctx, client, ref); err != nil {
		a.Threads.AppendError(err.Error())
	}
	select {
	case a.restart <- struct{}{}:
	default:
	}
	return nil
}

// applyNewSessionSelection copies the screen's model and effort onto a fresh
// session before its first turn: a fresh session starts with no saved
// selection, so the daemon would fall back to the config default.
func (a *App) applyNewSessionSelection(ctx context.Context, client *transport.Client, ref protocol.AgentRef) error {
	current := tuistate.UI.Get()
	if current.Model == "" && current.Effort == "" {
		return nil
	}
	selection, err := client.SetModel(ctx, ref.SessionID, current.Model, current.Effort)
	if err != nil {
		return err
	}
	a.setSelection(selection)
	return nil
}

// send submits text to the bound agent. A submit rejected because the server
// no longer knows the agent (the daemon restarted or swept it idle)
// re-attaches, which re-acquires the bound session, and retries once. A
// rejected submit was never accepted, so the prompt cannot run twice.
func (a *App) send(ctx context.Context, text string) error {
	client := a.currentClient()
	if client == nil {
		return errors.New("not connected to daemon")
	}
	_, err := client.SubmitInput(ctx, a.sessionID(), text)
	if err == nil {
		return nil
	}
	if attachErr := a.attach(ctx); attachErr != nil {
		return err
	}
	next := a.currentClient()
	if next == nil {
		return err
	}
	if _, retryErr := next.SubmitInput(ctx, a.sessionID(), text); retryErr != nil {
		return retryErr
	}
	return nil
}
