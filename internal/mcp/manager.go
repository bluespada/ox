package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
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

// Connector opens one transport. headers are already resolved. onToolsChanged
// fires when the server announces a changed tool list.
type Connector func(ctx context.Context, cfg *config.MCPServer, headers map[string]string, onToolsChanged func()) (TransportPair, error)

// Status is one server's connection state.
type Status string

const (
	StatusConnecting   Status = "connecting"
	StatusConnected    Status = "connected"
	StatusDisconnected Status = "disconnected"
	StatusDisabled     Status = "disabled"
	StatusFailed       Status = "failed"
	StatusNeedsAuth    Status = "needs-auth"
	StatusSigningIn    Status = "signing-in"
)

// AuthMethod names how a server authenticates.
type AuthMethod string

const (
	AuthNone     AuthMethod = "none"
	AuthKey      AuthMethod = "key"
	AuthOAuth    AuthMethod = "oauth"
	AuthProvider AuthMethod = "provider"
)

// AuthInfo says how one server authenticates and whether it holds a sign-in.
type AuthInfo struct {
	Method   AuthMethod
	SignedIn bool
	Source   string
	Scope    string
}

// ServerState is one server's reported state plus the facts a manager screen
// shows: what it connects to, the file it came from, and how it authenticates.
type ServerState struct {
	Name      string
	Status    Status
	ToolCount int
	Err       string
	Config    config.MCPServer
	// Target is the url for a remote server or the command and its arguments.
	Target string
	// File is the mcp.json the entry came from.
	File         string
	Auth         AuthInfo
	Protocol     string
	HasResources bool
	Tools        []ToolSummary
	AuthURL      string
}

// ToolSummary is one tool a connected server offers, by its raw name.
type ToolSummary struct {
	Name        string
	Description string
	Deferred    bool
}

// arrivalKind tells the collector what changed.
type arrivalKind int

const (
	arrivalConnect arrivalKind = iota
	arrivalDisconnect
	arrivalTools
	arrivalEnable
	arrivalDisable
	arrivalDeferred
	arrivalReconnect
	arrivalStatus
	arrivalRemove
	arrivalAdd
	arrivalSignIn
)

type arrival struct {
	kind         arrivalKind
	cfg          config.MCPServer
	session      *sdkmcp.ClientSession
	tools        []tools.Function
	reason       string
	hasResources bool
	status       Status
	protocol     string
	// tool is the one tool a deferred change applies to; empty means the
	// whole server.
	tool     string
	deferred bool
	authURL  string
	// attempt identifies the dial this arrival belongs to, so a superseded
	// dial's result is dropped.
	attempt uint64
}

// serverEntry is the collector's record of one server. Only the collector
// goroutine writes it, so it carries no lock.
type serverEntry struct {
	cfg          config.MCPServer
	signingIn    bool
	authURL      string
	session      *sdkmcp.ClientSession
	status       Status
	err          string
	tools        []tools.Function
	protocol     string
	hasResources bool
	attempt      uint64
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
	batch         *batcher
	collectWgDone chan struct{}
	// library is one entry per server in config order, read only by the
	// collector goroutine.
	library []*serverEntry
	// attempt numbers dials so a superseded one's arrival is dropped.
	attempt atomic.Uint64
	ctx     context.Context
	slots   map[string]*serverSlot
	cfgs    map[string]config.MCPServer
}

type viewState struct {
	functions []tools.Function
	states    []ServerState
	sessions  map[string]*sdkmcp.ClientSession
	cfgs      map[string]config.MCPServer
	slots     map[string]*serverSlot
	attempts  map[string]uint64
}

type Options struct {
	// Cwd is the workspace directory stdio servers resolve a relative cwd from
	// and that roots/list reports.
	Cwd       string
	Connector Connector
	Auth      AuthResolver
	CredStore CredentialStore
	Redactor  *Redactor
	OnTools   func()
	// OnState receives the whole server list after the collector publishes a
	// changed view. It runs on the collector goroutine, so it must not block.
	OnState    func([]ServerState)
	BatchQuiet time.Duration
	BatchMax   time.Duration
	LookupEnv  func(string) (string, bool)
}

// AuthResolver is the subset of auth.Resolver the MCP layer needs.
type AuthResolver interface {
	Resolve(providerID, cfgKey string) (string, error)
}

// NewManager builds a manager. A nil Connector selects production dial.
func NewManager(opts Options) *Manager { //nolint:gocritic // Options is a read-only value bag
	if opts.Connector == nil {
		cwd := opts.Cwd
		opts.Connector = func(ctx context.Context, cfg *config.MCPServer, headers map[string]string, onTools func()) (TransportPair, error) {
			return dialProduction(ctx, cfg, headers, onTools, cwd)
		}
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
	if opts.CredStore == nil {
		opts.CredStore = defaultCredentialStore()
	}
	m := &Manager{
		opts:     opts,
		arrivals: make(chan *arrival, maxPendingConnects),
	}
	m.batch = newBatcher(opts.BatchQuiet, opts.BatchMax)
	m.batch.onFlush = func(n int) {
		if opts.OnTools != nil {
			opts.OnTools()
		}
		if opts.OnState != nil {
			opts.OnState(m.States())
		}
	}
	m.view.Store(&viewState{sessions: map[string]*sdkmcp.ClientSession{}, cfgs: map[string]config.MCPServer{}, slots: map[string]*serverSlot{}, attempts: map[string]uint64{}})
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
	m.ctx = bctx
	m.collectWgDone = make(chan struct{})
	m.library = make([]*serverEntry, 0, len(res.Servers))
	m.slots = map[string]*serverSlot{}
	m.cfgs = map[string]config.MCPServer{}
	for i := range res.Servers {
		cfg := res.Servers[i]
		entry := &serverEntry{cfg: cfg, status: StatusDisabled}
		if cfg.Enabled {
			entry.status = StatusConnecting
		}
		m.library = append(m.library, entry)
		m.slots[cfg.Name] = &serverSlot{}
		m.cfgs[cfg.Name] = cfg
	}
	m.publish()
	go m.collect(bctx)
	for i := range m.library {
		entry := m.library[i]
		if !entry.cfg.Enabled {
			continue
		}
		m.startDial(entry)
	}
}

// publish builds the immutable view from the library and stores it. Called
// only by the collector goroutine, and once from Start before it runs.
func (m *Manager) publish() {
	states := make([]ServerState, 0, len(m.library))
	var functions []tools.Function
	seen := map[string]bool{}
	sessions := map[string]*sdkmcp.ClientSession{}
	cfgs := map[string]config.MCPServer{}
	attempts := map[string]uint64{}
	resourceServer := false
	for _, entry := range m.library {
		functions = append(functions, m.publishFunctions(entry, seen)...)
		cfgs[entry.cfg.Name] = entry.cfg
		attempts[entry.cfg.Name] = entry.attempt
		if entry.session != nil {
			sessions[entry.cfg.Name] = entry.session
		}
		if entry.status == StatusConnected && entry.hasResources {
			resourceServer = true
		}
		states = append(states, ServerState{
			Name:         entry.cfg.Name,
			Status:       entry.status,
			ToolCount:    len(entry.tools),
			Err:          entry.err,
			Config:       entry.cfg,
			Target:       targetOf(&entry.cfg),
			File:         entry.cfg.Source,
			Auth:         authInfoOf(&entry.cfg, m.opts.CredStore),
			Protocol:     entry.protocol,
			HasResources: entry.hasResources,
			Tools:        toolSummaries(entry),
			AuthURL:      entry.authURL,
		})
	}
	if resourceServer {
		functions = append(functions, m.resourceFunctions()...)
	}
	m.view.Store(&viewState{functions: functions, states: states, sessions: sessions, cfgs: cfgs, slots: m.slots, attempts: attempts})
}

// toolSummaries snapshots a connected entry's tools with deferred resolved
// per tool, so the wire carries no config lookup of its own.
func toolSummaries(entry *serverEntry) []ToolSummary {
	if entry.status != StatusConnected || len(entry.tools) == 0 {
		return nil
	}
	out := make([]ToolSummary, 0, len(entry.tools))
	for _, fn := range entry.tools {
		raw, ok := fn.(*toolFn)
		if !ok {
			continue
		}
		desc := fn.Definition().Description
		if i := strings.IndexByte(desc, '\n'); i >= 0 {
			desc = desc[:i]
		}
		out = append(out, ToolSummary{Name: raw.tool, Description: strings.TrimSpace(desc), Deferred: entry.cfg.DeferredFor(raw.tool)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// publishFunctions adapts one entry's tools, giving an opcode that collides
// across servers a hash suffix.
func (m *Manager) publishFunctions(entry *serverEntry, seen map[string]bool) []tools.Function {
	if entry.status != StatusConnected || len(entry.tools) == 0 {
		return nil
	}
	out := make([]tools.Function, 0, len(entry.tools))
	for _, fn := range entry.tools {
		name := fn.Definition().Name
		if seen[name] {
			name = name + "_" + ShortHash(name)
			fn = renameFunction(fn, name)
		}
		seen[name] = true
		out = append(out, fn)
	}
	return out
}

// resourceFunctions are the three resource tools published once any connected
// server advertises resources.
func (m *Manager) resourceFunctions() []tools.Function {
	return []tools.Function{
		m.newListResources(false),
		m.newListResources(true),
		m.newReadResource(),
	}
}

// targetOf is what a server connects to: the url, or the command and its
// arguments.
func targetOf(cfg *config.MCPServer) string {
	if cfg.Transport == config.TransportHTTP {
		return cfg.URL
	}
	parts := append([]string{cfg.Command}, cfg.Args...)
	return strings.TrimSpace(strings.Join(parts, " "))
}

// authInfoOf reads how one server authenticates and whether it holds a
// sign-in, from its config and the credential store.
func authInfoOf(cfg *config.MCPServer, store CredentialStore) AuthInfo {
	switch {
	case cfg.AuthProvider != "":
		return AuthInfo{Method: AuthProvider}
	case cfg.APIKey != "":
		return AuthInfo{Method: AuthKey}
	case !usesOAuth(cfg):
		return AuthInfo{Method: AuthNone}
	}
	info := AuthInfo{Method: AuthOAuth}
	if cfg.OAuthConfig != nil {
		info.Scope = cfg.OAuthConfig.Scope
	}
	if cred, ok, err := resolveCredential(store, cfg); err == nil && ok && (cred.Type == config.TypeOAuth || cred.Type == config.TypeAPIKey) {
		info.Method = AuthKey
		if cred.Type == config.TypeOAuth {
			info.Method = AuthOAuth
		}
		info.SignedIn = true
		info.Source = cred.Source
	}
	return info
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

// startDial numbers an attempt from the collector and dials off the collector
// goroutine, so the entry stays owned by the collector while the dial runs.
func (m *Manager) startDial(entry *serverEntry) {
	entry.attempt = m.attempt.Add(1)
	attempt := entry.attempt
	cfg := entry.cfg
	go m.dial(&cfg, attempt)
}

// dial resolves headers, dials, and lists tools, then sends the arrivals. It
// touches no manager state but the arrival channel.
func (m *Manager) dial(cfg *config.MCPServer, attempt uint64) {
	started := time.Now()
	budget := time.Duration(cfg.TimeoutMs) * time.Millisecond
	if budget <= 0 {
		budget = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(m.ctx, budget)
	defer cancel()
	logScope.Debugf("connect server=%q transport=%s scope=%s", cfg.Name, cfg.Transport, cfg.Scope)
	headers, err := m.resolveHeaders(cfg)
	if err != nil {
		logScope.Warnf("headers server=%q elapsed=%s err=%q", cfg.Name, time.Since(started).Round(time.Millisecond), m.opts.Redactor.Text(err.Error()))
		m.arrive(&arrival{kind: arrivalConnect, cfg: *cfg, attempt: attempt, reason: m.opts.Redactor.Text(err.Error()), status: statusForErr(err)})
		return
	}
	pair, err := m.opts.Connector(ctx, cfg, headers, func() {
		m.arrive(&arrival{kind: arrivalTools, cfg: *cfg, attempt: attempt})
	})
	if err != nil {
		logScope.Warnf("connect server=%q elapsed=%s err=%q", cfg.Name, time.Since(started).Round(time.Millisecond), m.opts.Redactor.Text(err.Error()))
		m.arrive(&arrival{kind: arrivalConnect, cfg: *cfg, attempt: attempt, reason: m.opts.Redactor.Text(err.Error()), status: statusForErr(err)})
		return
	}
	fns, resources, err := listTools(ctx, cfg, pair.Session, m.acquireFor(cfg.Name), m.opts.Redactor)
	if err != nil {
		_ = pair.Session.Close()
		logScope.Warnf("list-tools server=%q elapsed=%s err=%q", cfg.Name, time.Since(started).Round(time.Millisecond), m.opts.Redactor.Text(err.Error()))
		m.arrive(&arrival{kind: arrivalConnect, cfg: *cfg, attempt: attempt, reason: m.opts.Redactor.Text(err.Error()), status: statusForErr(err)})
		return
	}
	logScope.Infof("connected server=%q tools=%d elapsed=%s", cfg.Name, len(fns), time.Since(started).Round(time.Millisecond))
	m.arrive(&arrival{kind: arrivalConnect, cfg: *cfg, attempt: attempt, session: pair.Session, tools: fns, hasResources: resources, status: StatusConnected})
	go m.watchSession(cfg.Name, pair.Session, attempt)
}

func (m *Manager) arrive(a *arrival) {
	if m.arrivals == nil || m.ctx == nil {
		return
	}
	select {
	case m.arrivals <- a:
	case <-m.ctx.Done():
		if a.session != nil {
			_ = a.session.Close()
		}
	}
}

// watchSession waits for one session to end and reports the drop, so a server
// that exits stops being reported as connected.
func (m *Manager) watchSession(name string, session *sdkmcp.ClientSession, attempt uint64) {
	if session == nil {
		return
	}
	_ = session.Wait()
	m.arrive(&arrival{kind: arrivalDisconnect, cfg: config.MCPServer{Name: name}, status: StatusDisconnected, attempt: attempt})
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

// apply folds one arrival into the library and republishes. Only the collector
// goroutine calls it.
func (m *Manager) apply(a *arrival) {
	if a.kind == arrivalAdd {
		m.applyAdd(a)
		m.publish()
		return
	}
	entry := m.find(a.cfg.Name)
	if entry == nil {
		if a.session != nil {
			_ = a.session.Close()
		}
		return
	}
	switch a.kind {
	case arrivalTools:
		if a.attempt == entry.attempt {
			m.relist(entry)
		}
	case arrivalStatus:
		if a.attempt == entry.attempt && entry.session == nil {
			entry.status = a.status
		}
	case arrivalDisconnect:
		if a.attempt == entry.attempt && entry.status == StatusConnected {
			logScope.Debugf("disconnected server=%q", entry.cfg.Name)
			entry.status = StatusDisconnected
			m.dropSession(entry)
		}
	case arrivalEnable:
		if entry.status == StatusDisabled {
			entry.cfg.Enabled = true
			entry.status = StatusConnecting
			entry.err = ""
			m.startDial(entry)
		}
	case arrivalReconnect:
		if entry.status == StatusDisabled {
			return
		}
		m.dropSession(entry)
		entry.status = StatusConnecting
		entry.err = ""
		m.startDial(entry)
	case arrivalDisable:
		if entry.status != StatusDisabled {
			entry.cfg.Enabled = false
			entry.status = StatusDisabled
			entry.err = ""
			entry.protocol = ""
			entry.attempt = m.attempt.Add(1)
			m.dropSession(entry)
		}
	case arrivalDeferred:
		applyDeferred(&entry.cfg, a.tool, a.deferred)
		m.relist(entry)
	case arrivalRemove:
		m.dropSession(entry)
		entry.attempt = m.attempt.Add(1)
		m.library = removeEntry(m.library, entry)
		delete(m.slots, entry.cfg.Name)
		delete(m.cfgs, entry.cfg.Name)
	case arrivalAdd:
		if existing := m.find(a.cfg.Name); existing != nil {
			m.dropSession(existing)
			existing.cfg = a.cfg
			existing.authURL = ""
			existing.signingIn = false
			existing.err = ""
			existing.protocol = ""
			if a.cfg.Enabled {
				existing.status = StatusConnecting
				m.startDial(existing)
			} else {
				existing.status = StatusDisabled
			}
		} else {
			ne := &serverEntry{cfg: a.cfg, status: StatusDisabled}
			if a.cfg.Enabled {
				ne.status = StatusConnecting
			}
			m.library = append(m.library, ne)
			m.slots[a.cfg.Name] = &serverSlot{}
			m.cfgs[a.cfg.Name] = a.cfg
			if a.cfg.Enabled {
				m.startDial(ne)
			}
		}
	case arrivalSignIn:
		entry.signingIn = a.status == StatusSigningIn
		entry.authURL = a.authURL
		if a.status != "" {
			entry.status = a.status
		}
		if a.reason != "" {
			entry.err = a.reason
		}
	default:
		if a.attempt != 0 && a.attempt != entry.attempt {
			if a.session != nil {
				_ = a.session.Close()
			}
			return
		}
		m.applyConnect(entry, a)
	}
	m.publish()
}

// applyConnect records the result of one dial.
func (m *Manager) applyAdd(a *arrival) {
	if existing := m.find(a.cfg.Name); existing != nil {
		m.dropSession(existing)
		existing.cfg = a.cfg
		existing.authURL = ""
		existing.signingIn = false
		existing.err = ""
		existing.protocol = ""
		if a.cfg.Enabled {
			existing.status = StatusConnecting
			m.startDial(existing)
		} else {
			existing.status = StatusDisabled
		}
		return
	}
	ne := &serverEntry{cfg: a.cfg, status: StatusDisabled}
	if a.cfg.Enabled {
		ne.status = StatusConnecting
	}
	m.library = append(m.library, ne)
	m.slots[a.cfg.Name] = &serverSlot{}
	m.cfgs[a.cfg.Name] = a.cfg
	if a.cfg.Enabled {
		m.startDial(ne)
	}
}

func (m *Manager) applyConnect(entry *serverEntry, a *arrival) {
	status := a.status
	if status == "" {
		status = StatusFailed
	}
	logScope.Debugf("arrival server=%q status=%s tools=%d err=%q", entry.cfg.Name, status, len(a.tools), a.reason)
	if status == StatusConnected {
		m.dropSession(entry)
		entry.session = a.session
		entry.tools = a.tools
		entry.protocol = a.protocol
		entry.hasResources = a.hasResources
		entry.err = ""
		entry.status = StatusConnected
		return
	}
	if a.session != nil {
		_ = a.session.Close()
	}
	entry.status = status
	entry.err = a.reason
}

// dropSession closes and clears one server's live session and its tools.
func (m *Manager) dropSession(entry *serverEntry) {
	if entry.session != nil {
		_ = entry.session.Close()
		entry.session = nil
	}
	entry.tools = nil
	entry.hasResources = false
}

// relist lists the live session's tools again and republishes them with the
// current deferred settings.
func (m *Manager) relist(entry *serverEntry) {
	if entry.session == nil {
		return
	}
	ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
	defer cancel()
	fns, resources, err := listTools(ctx, &entry.cfg, entry.session, m.acquireFor(entry.cfg.Name), m.opts.Redactor)
	if err != nil {
		logScope.Warnf("relist server=%q err=%q", entry.cfg.Name, m.opts.Redactor.Text(err.Error()))
		return
	}
	entry.tools = fns
	entry.hasResources = resources
	m.publish()
}

func removeEntry(lib []*serverEntry, drop *serverEntry) []*serverEntry {
	out := lib[:0]
	for _, e := range lib {
		if e != drop {
			out = append(out, e)
		}
	}
	return out
}

func (m *Manager) find(name string) *serverEntry {
	for _, entry := range m.library {
		if entry.cfg.Name == name {
			return entry
		}
	}
	return nil
}

// Reconnect dials one server again, replacing its session. A disabled server
// stays disabled.
func (m *Manager) Reconnect(name string) {
	m.send(&arrival{kind: arrivalReconnect, cfg: config.MCPServer{Name: name}})
}

// SetEnabled turns one server on or off without a reload: disabling closes its
// session and drops its tools, enabling dials it again.
func (m *Manager) SetEnabled(name string, on bool) {
	kind := arrivalDisable
	if on {
		kind = arrivalEnable
	}
	m.send(&arrival{kind: kind, cfg: config.MCPServer{Name: name}})
}

// send posts one arrival, ignoring a manager that never started.
func (m *Manager) send(a *arrival) {
	if m.ctx == nil {
		return
	}
	m.arrive(a)
}

// SetDeferred sets whether one server's tool is deferred, or the whole server
// when tool is empty, and republishes its tools without reconnecting.
func (m *Manager) Remove(name string) {
	m.send(&arrival{kind: arrivalRemove, cfg: config.MCPServer{Name: name}})
}

func (m *Manager) Add(cfg config.MCPServer) { m.send(&arrival{kind: arrivalAdd, cfg: cfg}) }

func (m *Manager) setSignIn(name, url string, signing bool, status Status, reason string) {
	st := Status("")
	if signing {
		st = StatusSigningIn
	}
	m.send(&arrival{kind: arrivalSignIn, cfg: config.MCPServer{Name: name}, authURL: url, status: st, reason: reason})
}

func (m *Manager) SetDeferred(name, tool string, deferred bool) {
	m.send(&arrival{kind: arrivalDeferred, cfg: config.MCPServer{Name: name}, tool: tool, deferred: deferred})
}

// applyDeferred records one deferred change in the config shape the file uses.
func applyDeferred(cfg *config.MCPServer, tool string, deferred bool) {
	cfg.HasDeferred = true
	if tool == "" {
		cfg.DeferredAll = deferred
		cfg.DeferredTools = nil
		return
	}
	next := make(map[string]bool, len(cfg.DeferredTools)+1)
	for k, v := range cfg.DeferredTools {
		next[k] = v
	}
	next[tool] = deferred
	cfg.DeferredTools = next
}

// statusForErr classifies a connect error as needing sign-in or as a plain
// failure, so a screen shows the right word.
func statusForErr(err error) Status {
	if err == nil {
		return StatusFailed
	}
	var signIn signInRequiredError
	if errors.As(err, &signIn) {
		return StatusNeedsAuth
	}
	if needsAuth(err) {
		return StatusNeedsAuth
	}
	return StatusFailed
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

// bearer resolves the token a remote server authenticates with: the named
// ox provider's credential when auth.provider is set, else the server's own.
func (m *Manager) bearer(cfg *config.MCPServer) (string, error) {
	if cfg.AuthProvider != "" {
		if m.opts.Auth == nil {
			return "", fmt.Errorf("mcp: server %q: auth.provider %q has no credential resolver", cfg.Name, cfg.AuthProvider)
		}
		v, err := m.opts.Auth.Resolve(cfg.AuthProvider, "")
		if err != nil {
			return "", err
		}
		if v != "" {
			m.opts.Redactor.Add(v)
			return v, nil
		}
	}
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

// mergeEnv appends extra variables to the current environment, replacing an
// inherited variable of the same name.
func mergeEnv(extra map[string]string) []string {
	merged := append([]string{}, os.Environ()...)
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

// renamedFunction wraps a Function so its definition reports a new name while
// its call still runs the original tool.
type renamedFunction struct {
	tools.Function
	def tools.FunctionDefinition
}

func (f *renamedFunction) Definition() tools.FunctionDefinition { return f.def }

func renameFunction(fn tools.Function, name string) tools.Function {
	def := fn.Definition()
	def.Name = name
	return &renamedFunction{Function: fn, def: def}
}
