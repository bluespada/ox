package cli

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/bluespada/ox/internal/auth"
	"github.com/bluespada/ox/internal/config"
	oxmcp "github.com/bluespada/ox/internal/mcp"
)

// MCPDeps wires the mcp verbs. Nil fields use production defaults.
type MCPDeps struct {
	Auth    oxmcp.AuthResolver
	SignIn  func(ctx context.Context, cfg *config.MCPServer, store oxmcp.CredentialStore, prompt oxmcp.Prompt) (oxmcp.SignInResult, error)
	Prompt  func() oxmcp.Prompt
	Connect func(ctx context.Context, cfg *config.MCPServer, headers map[string]string) (oxmcp.TransportPair, error)
}

// NewMCPCommand builds the "ox mcp" tree: add, list, remove, enable, disable, auth.
func NewMCPCommand(deps MCPDeps) *Command {
	if deps.Auth == nil {
		deps.Auth = auth.DefaultResolver()
	}
	if deps.SignIn == nil {
		deps.SignIn = oxmcp.SignInVerb
	}
	if deps.Prompt == nil {
		deps.Prompt = oxmcp.DefaultPrompt
	}
	root := &Command{Use: "mcp", Short: "manage MCP servers"}
	root.AddCommand(
		newMCPAddCmd(),
		newMCPListCmd(deps),
		newMCPRemoveCmd(),
		newMCPEnableCmd(true),
		newMCPEnableCmd(false),
		newMCPAuthCmd(deps),
	)
	return root
}

func mcpScopeFile(scope string) (string, error) {
	switch scope {
	case "", "project", "local":
		cwd, _ := cwdOf()
		p, err := config.DefaultMCPPaths(cwd)
		if err != nil || len(p) == 0 {
			return "", fmt.Errorf("mcp: resolve project mcp.json: %w", err)
		}
		return p[len(p)-1].Path, nil
	case "global", "user":
		p, err := config.DefaultMCPPaths("")
		if err != nil || len(p) == 0 {
			return "", fmt.Errorf("mcp: resolve global mcp.json: %w", err)
		}
		// Writes go to ~/.ox/mcp.json; ~/.agents is a read-only shared layer.
		for _, layer := range p {
			if strings.HasSuffix(layer.Path, "/.ox/mcp.json") {
				return layer.Path, nil
			}
		}
		return p[len(p)-1].Path, nil
	default:
		return "", fmt.Errorf("mcp: unknown scope %q: use project or global", scope)
	}
}

func cwdOf() (string, error) {
	return os.Getwd()
}

func newMCPAddCmd() *Command {
	var scope, kind, prog, rawURL, cwd, desc string
	var timeout int
	var disabled bool
	var deferred string
	envKV := &multiFlag{}
	hdrKV := &multiFlag{}
	c := &Command{
		Use:   "add <name>",
		Short: "add or replace an MCP server",
		RunE: func(_ context.Context, cmd *Command, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("mcp: usage: ox mcp add <name>")
			}
			path, err := mcpScopeFile(scope)
			if err != nil {
				return err
			}
			srv := config.MCPServer{Name: args[0], Enabled: !disabled, Description: desc, TimeoutMs: timeout, Cwd: cwd, URL: rawURL}
			switch strings.ToLower(strings.TrimSpace(kind)) {
			case "stdio", "local", "command":
				srv.Transport = config.TransportStdio
			case "http", "remote":
				srv.Transport = config.TransportHTTP
			case "":
				switch {
				case strings.TrimSpace(prog) != "" && strings.TrimSpace(rawURL) == "":
					srv.Transport = config.TransportStdio
				case strings.TrimSpace(rawURL) != "" && strings.TrimSpace(prog) == "":
					srv.Transport = config.TransportHTTP
				default:
					return fmt.Errorf("mcp: one of --command or --url is required")
				}
			default:
				return fmt.Errorf("mcp: unknown type %q: use stdio or http", kind)
			}
			if srv.Transport == config.TransportStdio {
				fields := strings.Fields(prog)
				if len(fields) == 0 {
					return fmt.Errorf("mcp: --command is required for a stdio server")
				}
				srv.Command = fields[0]
				srv.Args = append([]string{}, fields[1:]...)
				srv.Env, err = kvPairs(envKV.values)
				if err != nil {
					return err
				}
				srv.URL, srv.Headers = "", nil
			} else {
				srv.Headers, err = kvPairs(hdrKV.values)
				if err != nil {
					return err
				}
				srv.Command, srv.Args, srv.Env, srv.Cwd = "", nil, nil, ""
			}
			if err := applyDeferredFlag(&srv, deferred); err != nil {
				return err
			}
			if err := config.UpsertMCPServer(path, &srv); err != nil {
				return err
			}
			fmt.Fprintf(cmd.Out(), "%s written to %s\n", srv.Name, path)
			return nil
		},
	}
	f := c.Flags()
	f.StringVar(&scope, "scope", "project", "scope to write: project or global")
	f.StringVar(&kind, "type", "", "transport: stdio or http")
	f.StringVar(&prog, "command", "", "program for a stdio server, with inline args")
	f.StringVar(&rawURL, "url", "", "endpoint for an http server")
	f.StringVar(&cwd, "cwd", "", "working directory for a stdio server")
	f.StringVar(&desc, "description", "", "one line describing the server")
	f.IntVar(&timeout, "timeout", config.DefaultMCPTimeoutMs, "connection budget in milliseconds")
	f.BoolVar(&disabled, "disabled", false, "write the entry disabled")
	f.StringVar(&deferred, "deferred", "", "deferred: true (default), false, or tool:false")
	f.Var(envKV, "env", "KEY=VALUE environment entry, repeatable")
	f.Var(hdrKV, "header", "NAME=VALUE header, repeatable")
	return c
}

type multiFlag struct{ values []string }

func (m *multiFlag) String() string { return strings.Join(m.values, ",") }
func (m *multiFlag) Set(v string) error {
	m.values = append(m.values, v)
	return nil
}

func kvPairs(pairs []string) (map[string]string, error) {
	if len(pairs) == 0 {
		return map[string]string{}, nil
	}
	out := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		k, v, ok := strings.Cut(pair, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("mcp: %q: want KEY=VALUE", pair)
		}
		out[strings.TrimSpace(k)] = v
	}
	return out, nil
}

func applyDeferredFlag(srv *config.MCPServer, raw string) error {
	raw = strings.TrimSpace(raw)
	switch raw {
	case "":
		srv.DeferredAll, srv.DeferredTools, srv.HasDeferred = true, nil, false
	case "true":
		srv.DeferredAll, srv.HasDeferred = true, true
	case "false":
		srv.DeferredAll, srv.HasDeferred = false, true
	default:
		// tool:false[,tool2:true]
		srv.DeferredAll, srv.HasDeferred = true, true
		srv.DeferredTools = map[string]bool{}
		for _, part := range strings.Split(raw, ",") {
			name, val, ok := strings.Cut(part, ":")
			if !ok {
				return fmt.Errorf("mcp: --deferred %q: want true, false, or tool:false", raw)
			}
			b, err := strconv.ParseBool(strings.TrimSpace(val))
			if err != nil {
				return fmt.Errorf("mcp: --deferred %q: want true, false, or tool:false", raw)
			}
			srv.DeferredTools[strings.TrimSpace(name)] = b
		}
	}
	return nil
}

func newMCPListCmd(deps MCPDeps) *Command {
	c := &Command{
		Use:   "list",
		Short: "connect every enabled MCP server and report its state",
		RunE: func(ctx context.Context, cmd *Command, _ []string) error {
			cwd, _ := cwdOf()
			paths, err := config.DefaultMCPPaths(cwd)
			if err != nil {
				return err
			}
			res := config.LoadMCPFiles(paths)
			mgr := oxmcp.NewManager(oxmcp.Options{Auth: deps.Auth, Connector: deps.Connect})
			mgr.Start(ctx, res)
			defer mgr.Close()
			// Wait briefly for connects to settle (bounded by the slowest timeout is
			// wrong for a list; cap the wait so the verb stays snappy).
			deadline := time.Now().Add(10 * time.Second)
			for time.Now().Before(deadline) {
				if allSettled(mgr.States()) {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			out := cmd.Out()
			redactor := mgr.Redactor()
			w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tSCOPE\tSTATUS\tTOOLS\tSOURCE\tERROR")
			states := mgr.States()
			for i := range states {
				st := &states[i]
				fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\n",
					redactor.Text(st.Name), redactor.Text(string(st.Config.Scope)),
					redactor.Text(string(st.Status)), st.ToolCount,
					redactor.Text(st.Config.Source), redactor.Text(st.Err))
			}
			_ = w.Flush()
			for _, warning := range res.Warnings {
				fmt.Fprintln(out, redactor.Text("warning: "+warning))
			}
			for _, sk := range res.Skipped {
				fmt.Fprintln(out, redactor.Text(fmt.Sprintf("skipped: %s: %s", sk.Name, sk.Reason)))
			}
			failed := 0
			for i := range states {
				st := &states[i]
				if st.Config.Enabled && st.Status != oxmcp.StatusConnected {
					failed++
				}
			}
			if failed > 0 {
				return fmt.Errorf("mcp: %d enabled server(s) not connected", failed)
			}
			return nil
		},
	}
	return c
}

func allSettled(states []oxmcp.ServerState) bool {
	for i := range states {
		s := &states[i]
		if s.Status == oxmcp.StatusConnecting {
			return false
		}
	}
	return true
}

func newMCPRemoveCmd() *Command {
	var scope string
	c := &Command{
		Use:   "remove <name>",
		Short: "remove an MCP server from one scope",
		RunE: func(_ context.Context, cmd *Command, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("mcp: usage: ox mcp remove <name>")
			}
			path, err := mcpScopeFile(scope)
			if err != nil {
				return err
			}
			if err := config.DeleteMCPServer(path, args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.Out(), "removed %s from %s\n", args[0], path)
			return nil
		},
	}
	c.Flags().StringVar(&scope, "scope", "project", "scope to edit: project or global")
	return c
}

func newMCPEnableCmd(enable bool) *Command {
	verb := "disable"
	if enable {
		verb = "enable"
	}
	var scope string
	c := &Command{
		Use:   verb + " <name>",
		Short: verb + " an MCP server in one scope",
		RunE: func(_ context.Context, cmd *Command, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("mcp: usage: ox mcp %s <name>", verb)
			}
			path, err := mcpScopeFile(scope)
			if err != nil {
				return err
			}
			paths, _ := config.DefaultMCPPaths(mustCwd())
			res := config.LoadMCPFiles(paths)
			srv, ok := res.Find(args[0])
			if !ok {
				return fmt.Errorf("mcp: no server named %q", args[0])
			}
			srv.Enabled = enable
			// Write into the chosen scope file; a project override wins next load.
			if err := config.UpsertMCPServer(path, srv); err != nil {
				return err
			}
			fmt.Fprintf(cmd.Out(), "%s %s=%v in %s\n", verb, args[0], enable, path)
			return nil
		},
	}
	c.Flags().StringVar(&scope, "scope", "project", "scope to write: project or global")
	return c
}

func newMCPAuthCmd(deps MCPDeps) *Command {
	c := &Command{
		Use:   "auth <name>",
		Short: "sign in to an http MCP server (OAuth)",
		RunE: func(ctx context.Context, cmd *Command, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("mcp: usage: ox mcp auth <name>")
			}
			cwd, _ := cwdOf()
			paths, err := config.DefaultMCPPaths(cwd)
			if err != nil {
				return err
			}
			res := config.LoadMCPFiles(paths)
			srv, ok := res.Find(args[0])
			if !ok {
				return fmt.Errorf("mcp: no server named %q", args[0])
			}
			store, ok := deps.Auth.(oxmcp.CredentialStore)
			if !ok {
				return fmt.Errorf("mcp: auth store does not support typed credentials")
			}
			prompt := deps.Prompt()
			// The redirect URI must be settled before discovery registers the
			// client; bind the listener first via a one-shot prompt shim.
			listener, err := oxmcp.ListenForRedirect()
			if err != nil {
				return err
			}
			defer listener.Close()
			prompt.RedirectURI = listener.URL()
			base := prompt.Redirect
			prompt.Redirect = func(c context.Context, authURL string) (string, error) {
				if base != nil {
					_ = authURL
				}
				return listener.Await(c)
			}
			prompt.ShowURL = func(u string) {
				fmt.Fprintln(cmd.Out(), "Open this URL to sign in:")
				fmt.Fprintln(cmd.Out(), u)
				oxmcp.OpenBrowser(u)
			}
			result, err := deps.SignIn(ctx, srv, store, prompt)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.Out(), result.Message)
			return nil
		},
	}
	return c
}

func mustCwd() string {
	cwd, _ := cwdOf()
	return cwd
}
