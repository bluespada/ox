package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/tools"
)

// TransportPair is what a Connector hands to the manager: a live session,
// or an error with a status. Tests supply an in-memory pair.
type TransportPair struct {
	Session *sdkmcp.ClientSession
}

// Connector opens one transport. headers are already resolved.
type Connector func(ctx context.Context, cfg *config.MCPServer, headers map[string]string) (TransportPair, error)

// Status is one server's connection state.
type Status string

const (
	StatusConnecting Status = "connecting"
	StatusConnected  Status = "connected"
	StatusDisabled   Status = "disabled"
	StatusFailed     Status = "failed"
	StatusNeedsAuth  Status = "needs-auth"
)

// ServerState is one server's reported state.
type ServerState struct {
	Name      string
	Status    Status
	ToolCount int
	Err       string
	Config    config.MCPServer
}

type arrival struct {
	cfg     config.MCPServer
	session *sdkmcp.ClientSession
	tools   []tools.Function
	reason  string
	status  Status
}

const maxPendingConnects = 64

// Manager owns background MCP connections for one agent. Dial goroutines
// mutate nothing; they send one arrival each. A single collector goroutine
// owns every table and publishes immutable views. No lock guards state.
type Manager struct {
	opts          Options
	arrivals      chan *arrival
	view          atomic.Pointer[viewState]
	stop          context.CancelFunc
	done          chan struct{}
	batch         *batcher
	collectWgDone chan struct{}
}

type viewState struct {
	functions []tools.Function
	states    []ServerState
}

type Options struct {
	Connector  Connector
	Auth       AuthResolver
	Redactor   *Redactor
	OnTools    func()
	BatchQuiet time.Duration
	BatchMax   time.Duration
	LookupEnv  func(string) (string, bool)
}

// AuthResolver is the subset of auth.Resolver the MCP layer needs.
type AuthResolver interface {
	Resolve(providerID, cfgKey string) (string, error)
}

// NewManager builds a manager. A nil Connector selects production dial.
func NewManager(opts Options) *Manager {
	if opts.Connector == nil {
		opts.Connector = dialProduction
	}
	if opts.Redactor == nil {
		opts.Redactor = NewRedactor()
	}
	if opts.BatchQuiet <= 0 {
		opts.BatchQuiet = 800 * time.Millisecond
	}
	if opts.BatchMax <= 0 {
		opts.BatchMax = 1200 * time.Millisecond
	}
	if opts.LookupEnv == nil {
		opts.LookupEnv = os.LookupEnv
	}
	m := &Manager{
		opts:     opts,
		arrivals: make(chan *arrival, maxPendingConnects),
		done:     make(chan struct{}),
	}
	m.batch = newBatcher(opts.BatchQuiet, opts.BatchMax)
	m.batch.onFlush = func(n int) {
		if opts.OnTools != nil {
			opts.OnTools()
		}
	}
	m.view.Store(&viewState{})
	return m
}

// Start launches background connects for every enabled server and the
// collector goroutine. It never blocks on a dial.
func (m *Manager) Start(ctx context.Context, res config.MCPResult) {
	logScope.Debugf("start servers=%d skipped=%d warnings=%d", len(res.Servers), len(res.Skipped), len(res.Warnings))
	for _, warning := range res.Warnings {
		logScope.Warnf("load: %s", warning)
	}
	for _, sk := range res.Skipped {
		logScope.Warnf("skip server=%q reason=%q source=%q", sk.Name, sk.Reason, sk.Source)
	}
	bctx, cancel := context.WithCancel(ctx)
	m.stop = cancel
	m.collectWgDone = make(chan struct{})
	go m.collect(bctx)
	for i := range res.Servers {
		if !res.Servers[i].Enabled {
			continue
		}
		go m.connectInBackground(bctx, &res.Servers[i])
	}
	m.publishNames(res.Enabled())
}

func (m *Manager) publishNames(enabled []*config.MCPServer) {
	// States for enabled servers show connecting until arrivals land.
	var states []ServerState
	for _, cfg := range enabled {
		states = append(states, ServerState{Name: cfg.Name, Status: StatusConnecting, Config: *cfg})
	}
	v := m.view.Load()
	next := &viewState{functions: append([]tools.Function(nil), v.functions...), states: states}
	m.view.Store(next)
}

// Functions returns the published tool set, safe from any goroutine.
func (m *Manager) Functions() []tools.Function {
	v := m.view.Load()
	if v == nil {
		return nil
	}
	return append([]tools.Function(nil), v.functions...)
}

// States returns the published server states.
func (m *Manager) States() []ServerState {
	v := m.view.Load()
	if v == nil {
		return nil
	}
	return append([]ServerState(nil), v.states...)
}

// Redactor returns the manager redactor.
func (m *Manager) Redactor() *Redactor { return m.opts.Redactor }

func (m *Manager) Close() {
	logScope.Debugf("close")
	if m.stop != nil {
		m.stop()
	}
	if m.collectWgDone != nil {
		<-m.collectWgDone
	}
}

// connectInBackground dials one server off the owner goroutine.
func (m *Manager) connectInBackground(ctx context.Context, cfg *config.MCPServer) {
	started := time.Now()
	budget := time.Duration(cfg.TimeoutMs) * time.Millisecond
	if budget <= 0 {
		budget = 30 * time.Second
	}
	dctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	logScope.Debugf("connect server=%q transport=%s scope=%s", cfg.Name, cfg.Transport, cfg.Scope)
	headers, err := m.resolveHeaders(cfg)
	if err != nil {
		logScope.Warnf("headers server=%q elapsed=%s err=%q", cfg.Name, time.Since(started).Round(time.Millisecond), m.opts.Redactor.Text(err.Error()))
		m.send(ctx, &arrival{cfg: *cfg, reason: m.opts.Redactor.Text(err.Error()), status: statusForErr(err)})
		return
	}
	pair, err := m.opts.Connector(dctx, cfg, headers)
	if err != nil {
		logScope.Warnf("connect server=%q elapsed=%s err=%q", cfg.Name, time.Since(started).Round(time.Millisecond), m.opts.Redactor.Text(err.Error()))
		m.send(ctx, &arrival{cfg: *cfg, reason: m.opts.Redactor.Text(err.Error()), status: StatusFailed})
		return
	}
	fns, err := FunctionsFor(dctx, cfg, pair.Session, m.opts.Redactor)
	if err != nil {
		_ = pair.Session.Close()
		logScope.Warnf("list-tools server=%q elapsed=%s err=%q", cfg.Name, time.Since(started).Round(time.Millisecond), m.opts.Redactor.Text(err.Error()))
		m.send(ctx, &arrival{cfg: *cfg, reason: m.opts.Redactor.Text(err.Error()), status: StatusFailed})
		return
	}
	logScope.Infof("connected server=%q tools=%d elapsed=%s", cfg.Name, len(fns), time.Since(started).Round(time.Millisecond))
	m.send(ctx, &arrival{cfg: *cfg, session: pair.Session, tools: fns, status: StatusConnected})
}

func statusForErr(err error) Status {
	if err != nil && strings.Contains(err.Error(), "needs authentication") {
		return StatusNeedsAuth
	}
	return StatusFailed
}

func (m *Manager) send(ctx context.Context, a *arrival) {
	select {
	case m.arrivals <- a:
	case <-ctx.Done():
		if a.session != nil {
			_ = a.session.Close()
		}
	}
}

func (m *Manager) collect(ctx context.Context) {
	defer close(m.collectWgDone)
	for {
		select {
		case <-ctx.Done():
			return
		case a := <-m.arrivals:
			m.apply(a)
			m.batch.notify()
		}
	}
}

func (m *Manager) apply(a *arrival) {
	logScope.Debugf("arrival server=%q status=%s tools=%d err=%q", a.cfg.Name, a.status, len(a.tools), a.reason)
	v := m.view.Load()
	var next viewState
	if v != nil {
		next = *v
	}
	// Replace this server's functions wholesale.
	var kept []tools.Function
	for _, fn := range next.functions {
		if f, ok := fn.(*toolFn); ok && f.server == a.cfg.Name {
			continue
		}
		kept = append(kept, fn)
	}
	if a.session != nil {
		kept = append(kept, a.tools...)
	}
	next.functions = kept
	var states []ServerState
	found := false
	for i := range next.states {
		s := next.states[i]
		if s.Name == a.cfg.Name {
			st := a.status
			if st == "" {
				st = StatusFailed
			}
			states = append(states, ServerState{Name: a.cfg.Name, Status: st, ToolCount: len(a.tools), Err: a.reason, Config: a.cfg})
			found = true
		} else {
			states = append(states, s)
		}
	}
	if !found {
		st := a.status
		if st == "" {
			st = StatusFailed
		}
		states = append(states, ServerState{Name: a.cfg.Name, Status: st, ToolCount: len(a.tools), Err: a.reason, Config: a.cfg})
	}
	next.states = states
	m.view.Store(&next)
}

// resolveHeaders expands env/header references and attaches the bearer.
func (m *Manager) resolveHeaders(cfg *config.MCPServer) (map[string]string, error) {
	headers := map[string]string{}
	for k, v := range cfg.Headers {
		headers[k] = m.expand(v)
	}
	if cfg.Transport == config.TransportHTTP {
		bearer, err := m.bearer(cfg)
		if err != nil {
			return nil, err
		}
		if bearer != "" {
			if _, ok := headers["Authorization"]; !ok {
				headers["Authorization"] = "Bearer " + bearer
			}
		}
	}
	return headers, nil
}

func (m *Manager) bearer(cfg *config.MCPServer) (string, error) {
	if m.opts.Auth != nil {
		v, err := m.opts.Auth.Resolve(cfg.CredentialID(), cfg.APIKey)
		if err != nil {
			return "", err
		}
		if v != "" {
			m.opts.Redactor.Add(v)
			return v, nil
		}
	}
	if cfg.APIKey != "" {
		v := m.expand(cfg.APIKey)
		if v != "" {
			m.opts.Redactor.Add(v)
			return v, nil
		}
	}
	return "", nil
}

// BearerFor resolves the bearer token for tests and the CLI seam.
func BearerFor(cfg *config.MCPServer, auth AuthResolver) (string, error) {
	if auth == nil {
		return "", nil
	}
	return auth.Resolve(cfg.CredentialID(), cfg.APIKey)
}

func (m *Manager) expand(value string) string {
	return expandWith(value, m.opts.LookupEnv)
}

func expandRef(value string) string {
	return expandWith(value, os.LookupEnv)
}

func expandWith(value string, lookup func(string) (string, bool)) string {
	if !strings.Contains(value, "$") {
		return value
	}
	var b strings.Builder
	for i := 0; i < len(value); {
		if value[i] != '$' {
			b.WriteByte(value[i])
			i++
			continue
		}
		if i+1 < len(value) && value[i+1] == '{' {
			end := strings.IndexByte(value[i:], '}')
			if end < 0 {
				b.WriteString(value[i:])
				break
			}
			inner := value[i+2 : i+end]
			name, def := inner, ""
			hasDef := false
			if idx := strings.Index(inner, ":-"); idx >= 0 {
				name, def, hasDef = inner[:idx], inner[idx+2:], true
			}
			if v, ok := lookup(name); ok && v != "" {
				b.WriteString(v)
			} else if hasDef {
				b.WriteString(def)
			}
			i += end + 1
			continue
		}
		j := i + 1
		for j < len(value) && (value[j] >= 'A' && value[j] <= 'Z' || value[j] >= 'a' && value[j] <= 'z' || value[j] >= '0' && value[j] <= '9' || value[j] == '_') {
			j++
		}
		if j == i+1 {
			b.WriteByte('$')
			i++
			continue
		}
		if v, ok := lookup(value[i+1 : j]); ok {
			b.WriteString(v)
		}
		i = j
	}
	return b.String()
}

// dialProduction opens the real transport for one entry.
func dialProduction(ctx context.Context, cfg *config.MCPServer, headers map[string]string) (TransportPair, error) {
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "ox", Version: "1.0"}, nil)
	switch cfg.Transport {
	case config.TransportStdio:
		env := expandEnvMap(cfg.Env)
		cmd := exec.Command(cfg.Command, cfg.Args...)
		if len(env) > 0 {
			cmd.Env = mergeEnv(env)
		}
		if cfg.Cwd != "" {
			cmd.Dir = cfg.Cwd
		}
		session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: cmd, TerminateDuration: 2 * time.Second}, nil)
		if err != nil {
			return TransportPair{}, fmt.Errorf("mcp: server %q: connect: %w", cfg.Name, err)
		}
		return TransportPair{Session: session}, nil
	case config.TransportHTTP:
		transport := &sdkmcp.StreamableClientTransport{Endpoint: cfg.URL, MaxRetries: -1}
		if len(headers) > 0 {
			transport.HTTPClient = headerClient(nil, headers)
		}
		session, err := client.Connect(ctx, transport, nil)
		if err != nil {
			return TransportPair{}, fmt.Errorf("mcp: server %q: connect: %w", cfg.Name, err)
		}
		return TransportPair{Session: session}, nil
	default:
		return TransportPair{}, fmt.Errorf("mcp: server %q: transport %q is not implemented", cfg.Name, cfg.Transport)
	}
}

func expandEnvMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = expandRef(v)
	}
	return out
}

func mergeEnv(extra map[string]string) []string {
	env := os.Environ()
	merged := append([]string{}, env...)
	for k, v := range extra {
		found := false
		for i, e := range merged {
			if strings.HasPrefix(e, k+"=") {
				merged[i] = k + "=" + v
				found = true
				break
			}
		}
		if !found {
			merged = append(merged, k+"="+v)
		}
	}
	return merged
}

var _ = json.Marshal
