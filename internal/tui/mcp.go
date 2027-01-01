package tui

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/commands"
	"github.com/bluespada/ox/internal/tui/components/statusline"
	tuistate "github.com/bluespada/ox/internal/tui/state"
	"github.com/bluespada/ox/internal/util/fuzzy"
)

const mcpTimeout = 5 * time.Second

// openMCP shows the picker and fetches the server list. A subcommand arg
// such as reconnect runs directly without opening the list.
func (a *App) openMCP(args string) {
	a.closeCompletions()
	if a.closeSessionsIfOpen() {
		// sessions picker already closed by helper; fall through to MCP
	}
	fields := strings.Fields(strings.TrimSpace(args))
	if len(fields) >= 1 {
		switch fields[0] {
		case "reconnect":
			if len(fields) == 2 {
				a.mcpAction(fields[1], protocol.MCPActionReconnect, "", false, true)
				return
			}
			a.Threads.AppendError("usage: /mcp reconnect <server>")
			return
		case "sign-in", "signin":
			if len(fields) == 2 {
				a.mcpAction(fields[1], protocol.MCPActionSignIn, "", false, true)
				return
			}
			a.Threads.AppendError("usage: /mcp sign-in <server>")
			return
		case "remove":
			if len(fields) == 2 {
				a.mcpAction(fields[1], protocol.MCPActionRemove, "", false, true)
				return
			}
			a.Threads.AppendError("usage: /mcp remove <server>")
			return
		case "add":
			if spec, err := parseMCPAddArgs(fields[1:]); err == nil {
				a.mcpAdd(spec)
			} else {
				a.Threads.AppendError(err.Error())
			}
			return
		}
	}
	tuistate.MCP.Update(func(s *tuistate.MCPState) {
		s.Open = true
		s.Loading = true
		s.Error = ""
		if len(s.All) > 0 {
			// Closed picker cleared the rows. Rebuild them from the cached
			// list so the first key press lands on a row instead of nothing
			// while the refetch is in flight.
			s.Query = args
			rebuildMCPState(s)
		} else if s.Page == tuistate.MCPPageList {
			s.Rows, s.Header = buildMCPListRows(s.All, args)
		}
	})
	a.shell.MCP.Select(0)
	statusline.SetOverlay(commands.MCPHints())
	a.fetchMCP()
}

func (a *App) closeSessionsIfOpen() bool {
	if tuistate.Sessions.Get().Open {
		a.closeResume()
		return true
	}
	return false
}

// fetchMCP asks the daemon for the server list and rebuilds rows for the
// current page. It runs once per open: the daemon pushes every later change
// on TopicMCPState, so there is no poll loop.
func (a *App) fetchMCP() {
	client := a.currentClient()
	sessionID := a.sessionID()
	if client == nil || sessionID == "" {
		tuistate.MCP.Update(func(s *tuistate.MCPState) { s.Loading = false })
		return
	}
	seq := a.mcpSeq.Add(1)
	ranch.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), mcpTimeout)
		all, err := client.MCP(ctx, sessionID)
		cancel()
		if a.mcpSeq.Load() != seq || !tuistate.MCP.Get().Open {
			return
		}
		tuistate.MCP.Update(func(s *tuistate.MCPState) {
			s.Loading = false
			if err != nil {
				s.Error = err.Error()
				return
			}
			s.Error = ""
			s.All = all
			rebuildMCPState(s)
		})
	})
}

// applyMCPState replaces the cached server list with the snapshot the daemon
// pushed, and rebuilds the rows for whatever page is showing. It also clears
// Loading and Error, which the poll used to own: the push is authoritative, so
// a pressed-and-forgotten fetch must not leave the picker stuck on "Loading…".
func (a *App) applyMCPState(all []protocol.MCPServerSummary) {
	tuistate.MCP.Update(func(s *tuistate.MCPState) {
		s.All = all
		s.Loading = false
		s.Error = ""
		rebuildMCPState(s)
	})
}

// closeMCP hides the picker and gives the footer back to the status line.
func (a *App) closeMCP() {
	a.mcpSeq.Add(1)
	tuistate.MCP.Update(func(s *tuistate.MCPState) {
		s.Open = false
		s.Rows = nil
		s.Header = nil
		s.Loading = false
		s.Error = ""
		s.Confirm = false
		s.ConfirmLabel = ""
		s.TokenFor = ""
		s.Page = tuistate.MCPPageList
		s.Trail = nil
		s.Server = ""
	})
	statusline.ClearOverlay()
}

// moveMCP shifts the picker cursor by delta, clamped to the rows.
func (a *App) moveMCP(delta int) {
	a.shell.MCP.Move(delta, len(tuistate.MCP.Get().Rows))
}

// backMCP walks one page back, or closes from the list page.
func (a *App) backMCP() bool {
	state := tuistate.MCP.Get()
	if state.TokenFor != "" {
		tuistate.MCP.Update(func(s *tuistate.MCPState) { s.TokenFor = "" })
		if a.Composer != nil {
			a.Composer.Obscure = false
			a.Composer.Placeholder = "Message ox"
			a.Composer.Replace(0, len(a.Composer.Draft()), "")
		}
		return true
	}
	// Esc cancels a pending Disable/Remove prompt before it leaves the page.
	if state.Confirm {
		tuistate.MCP.Update(func(s *tuistate.MCPState) {
			s.Confirm = false
			s.ConfirmLabel = ""
		})
		return true
	}
	if len(state.Trail) == 0 && state.Page == tuistate.MCPPageList {
		a.closeMCP()
		return true
	}
	tuistate.MCP.Update(func(s *tuistate.MCPState) {
		s.Confirm = false
		s.ConfirmLabel = ""
		if n := len(s.Trail); n > 0 {
			s.Page = s.Trail[n-1]
			s.Trail = s.Trail[: n-1 : n-1]
		} else {
			// A state built outside descent has no trail; fall back to the
			// natural parent so Esc still walks out instead of closing.
			s.Page = mcpParentPage(s.Page)
		}
		if s.Page == tuistate.MCPPageList {
			s.Server = ""
		}
		rebuildMCPState(s)
	})
	a.shell.MCP.Select(0)
	return true
}

// acceptMCP runs Enter on the selected row for the current page.
func (a *App) acceptMCP() {
	state := tuistate.MCP.Get()
	idx := a.shell.MCP.Selected()
	if idx < 0 || idx >= len(state.Rows) {
		return
	}
	row := state.Rows[idx]
	switch state.Page {
	case tuistate.MCPPageList:
		a.openServer(row.Label)
	case tuistate.MCPPageServer:
		a.serverAction(row)
	case tuistate.MCPPageDeferred:
		a.deferredAction(row)
	case tuistate.MCPPageTools:
		a.toggleTool(row)
	}
}

func (a *App) openServer(name string) {
	tuistate.MCP.Update(func(s *tuistate.MCPState) {
		s.Server = name
		descend(s, tuistate.MCPPageServer)
		s.Confirm = false
		rebuildMCPState(s)
	})
	a.shell.MCP.Select(0)
}

func (a *App) serverAction(row tuistate.MCPRow) {
	state := tuistate.MCP.Get()
	srv := findServer(state.All, state.Server)
	if srv == nil {
		return
	}
	switch row.Kind {
	case "enable":
		a.mcpAction(srv.Name, protocol.MCPActionSetEnabled, "", true, false)
	case "disable", "remove":
		want := "Disable?  yes   no"
		if row.Kind == "remove" {
			want = "Remove?  yes   no"
		}
		if !state.Confirm || state.ConfirmLabel != want {
			tuistate.MCP.Update(func(s *tuistate.MCPState) { s.Confirm = true; s.ConfirmLabel = want })
			return
		}
		tuistate.MCP.Update(func(s *tuistate.MCPState) { s.Confirm = false; s.ConfirmLabel = "" })
		if row.Kind == "remove" {
			a.mcpAction(srv.Name, protocol.MCPActionRemove, "", false, false)
		} else {
			a.mcpAction(srv.Name, protocol.MCPActionSetEnabled, "", false, false)
		}
	case "signin":
		if srv.Status != "signing-in" {
			a.mcpAction(srv.Name, protocol.MCPActionSignIn, "", false, false)
		}
	case "token":
		tuistate.MCP.Update(func(s *tuistate.MCPState) { s.TokenFor = srv.Name })
		if a.Composer != nil {
			a.Composer.Obscure = true
			a.Composer.Placeholder = "token for " + srv.Name
		}
	case "signing-in":
	case "reconnect":
		a.mcpAction(srv.Name, protocol.MCPActionReconnect, "", false, false)
	case "tools":
		tuistate.MCP.Update(func(s *tuistate.MCPState) { descend(s, tuistate.MCPPageTools); rebuildMCPState(s) })
		a.shell.MCP.Select(0)
	case "deferred":
		tuistate.MCP.Update(func(s *tuistate.MCPState) { descend(s, tuistate.MCPPageDeferred); rebuildMCPState(s) })
		a.shell.MCP.Select(0)
	}
}

func (a *App) deferredAction(row tuistate.MCPRow) {
	state := tuistate.MCP.Get()
	switch row.Kind {
	case "deferred-all":
		a.mcpAction(state.Server, protocol.MCPActionSetDeferred, "", true, false)
	case "deferred-none":
		a.mcpAction(state.Server, protocol.MCPActionSetDeferred, "", false, false)
	case "deferred-tools":
		tuistate.MCP.Update(func(s *tuistate.MCPState) { descend(s, tuistate.MCPPageTools); rebuildMCPState(s) })
		a.shell.MCP.Select(0)
	}
}

func (a *App) toggleTool(row tuistate.MCPRow) {
	state := tuistate.MCP.Get()
	srv := findServer(state.All, state.Server)
	if srv == nil {
		return
	}
	// enabled in MCPAction means deferred for set_deferred.
	next := true
	for _, t := range srv.Tools {
		if t.Name == row.Tool {
			next = !t.Deferred
			break
		}
	}
	a.mcpAction(state.Server, protocol.MCPActionSetDeferred, row.Tool, next, false)
}

// mcpAction sends one action and refetches. direct=true surfaces errors
// on the transcript even when the picker is closed.
func (a *App) mcpActionToken(server, token string) {
	client := a.currentClient()
	if client == nil {
		a.Threads.AppendError("not connected to daemon")
		return
	}
	sessionID := a.sessionID()
	ranch.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), mcpTimeout)
		defer cancel()
		if err := client.MCPActionToken(ctx, sessionID, server, protocol.MCPActionSetToken, "", token, false); err != nil {
			a.Threads.AppendError(fmt.Sprintf("mcp %s: %v", server, err))
			return
		}
		if tuistate.MCP.Get().Open {
			a.fetchMCP()
		}
	})
}

func (a *App) mcpAdd(spec protocol.MCPAddSpec) {
	client := a.currentClient()
	if client == nil {
		a.Threads.AppendError("not connected to daemon")
		return
	}
	sessionID := a.sessionID()
	ranch.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), mcpTimeout)
		defer cancel()
		if err := client.MCPAdd(ctx, sessionID, spec); err != nil {
			a.Threads.AppendError(fmt.Sprintf("mcp %s: %v", spec.Name, err))
			return
		}
		if tuistate.MCP.Get().Open {
			a.fetchMCP()
		}
	})
}

func parseMCPAddArgs(args []string) (protocol.MCPAddSpec, error) {
	if len(args) < 1 {
		return protocol.MCPAddSpec{}, fmt.Errorf("usage: /mcp add <name> -- <command> [args...]")
	}
	spec := protocol.MCPAddSpec{Name: args[0], Enabled: true, DeferredAll: true}
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--url":
			if i+1 >= len(rest) {
				return spec, fmt.Errorf("usage: /mcp add <name> --url <url>")
			}
			spec.URL = rest[i+1]
			i++
		case "--scope":
			if i+1 >= len(rest) {
				return spec, fmt.Errorf("usage: /mcp add <name> --scope project|global -- ...")
			}
			spec.Scope = rest[i+1]
			i++
		case "--disabled":
			spec.Enabled = false
		case "--deferred=false":
			spec.HasDeferred, spec.DeferredAll = true, false
		case "--deferred=true":
			spec.HasDeferred, spec.DeferredAll = true, true
		case "--":
			cmd := rest[i+1:]
			if len(cmd) == 0 {
				return spec, fmt.Errorf("usage: /mcp add <name> -- <command> [args...]")
			}
			spec.Command, spec.Args = cmd[0], cmd[1:]
			i = len(rest)
		default:
			return spec, fmt.Errorf("unknown add flag %q", rest[i])
		}
	}
	if spec.URL == "" && spec.Command == "" {
		return spec, fmt.Errorf("usage: /mcp add <name> -- <command> [args...]")
	}
	if spec.URL != "" && spec.Command != "" {
		return spec, fmt.Errorf("mcp add: give either --url or -- <command>, not both")
	}
	return spec, nil
}

func (a *App) mcpAction(server, action, tool string, enabled, direct bool) {
	client := a.currentClient()
	if client == nil {
		a.Threads.AppendError("not connected to daemon")
		return
	}
	sessionID := a.sessionID()
	ranch.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), mcpTimeout)
		defer cancel()
		if err := client.MCPAction(ctx, sessionID, server, action, tool, enabled); err != nil {
			a.Threads.AppendError(fmt.Sprintf("mcp %s: %v", server, err))
			return
		}
		if tuistate.MCP.Get().Open {
			a.fetchMCP()
		}
	})
}

func findServer(all []protocol.MCPServerSummary, name string) *protocol.MCPServerSummary {
	for i := range all {
		if all[i].Name == name {
			return &all[i]
		}
	}
	return nil
}

func needsAttention(s protocol.MCPServerSummary) bool {
	switch s.Status {
	case "failed", "needs-auth", "disconnected", "connecting", "signing-in":
		return true
	}
	return false
}

// mcpParentPage is the page back walks to when no trail was recorded: the
// tools and deferred pages belong to the server page, and the server page
// belongs to the list.
func mcpParentPage(page int) int {
	switch page {
	case tuistate.MCPPageTools, tuistate.MCPPageDeferred:
		return tuistate.MCPPageServer
	default:
		return tuistate.MCPPageList
	}
}

// descend moves the picker to page and pushes the page it left onto Trail so
// Esc returns there. The trail is cloned because Update hands fn a shallow
// copy: appending in place would write into the slice a published state holds.
func descend(s *tuistate.MCPState, page int) {
	s.Trail = append(slices.Clone(s.Trail), s.Page)
	s.Page = page
}

func rebuildMCPState(s *tuistate.MCPState) {
	switch s.Page {
	case tuistate.MCPPageServer:
		s.Rows, s.Header = buildServerRows(s.All, s.Server)
	case tuistate.MCPPageDeferred:
		s.Rows, s.Header = buildDeferredRows(s.All, s.Server)
	case tuistate.MCPPageTools:
		s.Rows, s.Header = buildToolRows(s.All, s.Server)
	default:
		s.Rows, s.Header = buildMCPListRows(s.All, s.Query)
	}
}

// buildMCPListRows orders attention servers first behind the heading,
// then the rest in daemon order. Query fuzzy-filters by name.
func buildMCPListRows(all []protocol.MCPServerSummary, query string) ([]tuistate.MCPRow, []string) {
	filtered := fuzzy.Rank(all, query, func(s protocol.MCPServerSummary) []fuzzy.Field {
		return []fuzzy.Field{{Text: s.Name, Weight: 2}, {Text: s.Status, Weight: 1}}
	})
	var rows []tuistate.MCPRow
	var header []string
	attention := 0
	for _, s := range filtered {
		if needsAttention(s) {
			attention++
		}
	}
	if attention > 0 {
		header = []string{"Needs attention", ""}
	}
	for _, s := range filtered {
		if needsAttention(s) {
			rows = append(rows, tuistate.MCPRow{Label: s.Name, Detail: serverDetail(s), Kind: "server"})
		}
	}
	for _, s := range filtered {
		if !needsAttention(s) {
			rows = append(rows, tuistate.MCPRow{Label: s.Name, Detail: serverDetail(s), Kind: "server"})
		}
	}
	return rows, header
}

func serverDetail(s protocol.MCPServerSummary) string {
	parts := []string{s.Status}
	if s.Status == "connected" {
		parts = append(parts, fmt.Sprintf("%d tools", s.ToolCount))
		if s.DeferredAll {
			parts = append(parts, "deferred")
		}
	} else if s.AuthMethod != "" && s.AuthMethod != "none" {
		parts = append(parts, s.AuthMethod)
	}
	if s.File != "" {
		parts = append(parts, s.File)
	}
	return strings.Join(parts, " · ")
}

func buildServerRows(all []protocol.MCPServerSummary, name string) ([]tuistate.MCPRow, []string) {
	srv := findServer(all, name)
	if srv == nil {
		return nil, []string{"This server is no longer configured."}
	}
	header := serverHeader(*srv)
	if !srv.Enabled || srv.Status == "disabled" {
		return []tuistate.MCPRow{{Label: "Enable", Detail: "saved to " + srv.File, Kind: "enable"}, {Label: "Remove", Detail: "delete from " + srv.File, Kind: "remove"}}, header
	}
	rows := make([]tuistate.MCPRow, 0, 7)
	if srv.Transport == "http" && srv.Status != "connected" {
		if srv.Status == "signing-in" {
			rows = append(rows, tuistate.MCPRow{Label: "Signing in", Detail: srv.AuthURL, Kind: "signing-in"})
		} else {
			rows = append(rows, tuistate.MCPRow{Label: "Sign in", Detail: "browser OAuth", Kind: "signin"})
			rows = append(rows, tuistate.MCPRow{Label: "Token", Detail: "paste an API token", Kind: "token"})
		}
	}
	rows = append(rows, tuistate.MCPRow{Label: "Reconnect", Kind: "reconnect"})
	rows = append(rows, tuistate.MCPRow{Label: "Tools", Detail: fmt.Sprintf("%d offered", srv.ToolCount), Kind: "tools"})
	rows = append(rows, tuistate.MCPRow{Label: "Deferred", Detail: deferredSummary(*srv), Kind: "deferred"})
	rows = append(rows, tuistate.MCPRow{Label: "Disable", Detail: "saved to " + srv.File, Kind: "disable"})
	rows = append(rows, tuistate.MCPRow{Label: "Remove", Detail: "delete from " + srv.File, Kind: "remove"})
	return rows, header
}

func serverHeader(s protocol.MCPServerSummary) []string {
	lines := []string{}
	first := s.Name + " · " + s.Status
	if s.Target != "" {
		first += " · " + s.Target
	}
	if s.File != "" {
		first += " · " + s.File
	}
	lines = append(lines, first)
	if s.Protocol != "" {
		lines = append(lines, "protocol "+s.Protocol)
	}
	if s.Error != "" {
		lines = append(lines, "error: "+s.Error)
	}
	if s.Status == "signing-in" && s.AuthURL != "" {
		lines = append(lines, "sign-in: "+s.AuthURL)
	}
	return lines
}

func deferredSummary(s protocol.MCPServerSummary) string {
	if len(s.DeferredTools) > 0 {
		return fmt.Sprintf("per tool · %d overrides", len(s.DeferredTools))
	}
	if s.DeferredAll {
		return "all tools"
	}
	return "none"
}

func buildDeferredRows(all []protocol.MCPServerSummary, name string) ([]tuistate.MCPRow, []string) {
	srv := findServer(all, name)
	if srv == nil {
		return nil, nil
	}
	allMark, noneMark := "", ""
	if srv.DeferredAll && len(srv.DeferredTools) == 0 {
		allMark = "✓ "
	} else if !srv.DeferredAll && len(srv.DeferredTools) == 0 {
		noneMark = "✓ "
	}
	overrides := "no overrides"
	if len(srv.DeferredTools) > 0 {
		overrides = fmt.Sprintf("%d overrides", len(srv.DeferredTools))
	}
	rows := []tuistate.MCPRow{
		{Label: allMark + "All tools deferred", Detail: "hidden from prompt, callable in codemode", Kind: "deferred-all"},
		{Label: noneMark + "None deferred", Detail: "injected into the prompt", Kind: "deferred-none"},
		{Label: "Per tool…", Detail: overrides, Kind: "deferred-tools"},
	}
	return rows, serverHeader(*srv)
}

func buildToolRows(all []protocol.MCPServerSummary, name string) ([]tuistate.MCPRow, []string) {
	srv := findServer(all, name)
	if srv == nil {
		return nil, nil
	}
	header := serverHeader(*srv)
	if srv.Status != "connected" {
		if srv.Status == "needs-auth" {
			header = append(header, "its tools show here once you sign in")
		} else {
			header = append(header, "its tools show here once connected")
		}
		return nil, header
	}
	tools := append([]protocol.MCPToolSummary(nil), srv.Tools...)
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	rows := make([]tuistate.MCPRow, 0, len(tools))
	for _, tool := range tools {
		marker := "direct"
		if tool.Deferred {
			marker = "deferred"
		}
		detail := marker
		if tool.Description != "" {
			detail += " · " + tool.Description
		}
		rows = append(rows, tuistate.MCPRow{Label: tool.Name, Detail: detail, Kind: "tool", Tool: tool.Name})
	}
	return rows, header
}
