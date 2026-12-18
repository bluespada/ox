package sessions

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/tailscale/hujson"

	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/util/resolve"
)

// StoreVersion is the snapshot schema version.
const StoreVersion = 1

// DefaultRoot returns ~/.ox/sessions.
func DefaultRoot() (string, error) {
	resolver, err := resolve.Default()
	if err != nil {
		return "", err
	}
	return resolver.SessionsDir(), nil
}

// EntryKind identifies one tree entry.
type EntryKind string

const (
	KindMessage EntryKind = "message"
	KindCursor  EntryKind = "cursor"
)

// Entry is one immutable session tree node, shared by snapshot and journal.
type Entry struct {
	ID         string               `json:"id"`
	Seq        int64                `json:"seq"`
	ParentID   string               `json:"parentId,omitempty"`
	Kind       EntryKind            `json:"kind"`
	Time       string               `json:"time"`
	Message    *transport.Message   `json:"message,omitempty"`
	Model      string               `json:"model,omitempty"`
	StopReason transport.StopReason `json:"stopReason,omitempty"`
	Error      string               `json:"error,omitempty"`
	Usage      *transport.Usage     `json:"usage,omitempty"`
	Target     string               `json:"target,omitempty"`
}

// MessageMeta holds assistant metadata stored beside a message.
type MessageMeta struct {
	Model      string
	StopReason transport.StopReason
	Error      string
	Usage      *transport.Usage
}

// Parent links a forked session to the session and entry it forked from.
type Parent struct {
	SessionID string `json:"sessionId"`
	EntryID   string `json:"entryId"`
}

type document struct {
	Version    int     `json:"version"`
	ID         string  `json:"id"`
	Generation int     `json:"generation"`
	CWD        string  `json:"cwd"`
	CreatedAt  string  `json:"createdAt"`
	Parent     *Parent `json:"parent,omitempty"`
	LastSeq    int64   `json:"lastSeq"`
	LeafID     string  `json:"leafId,omitempty"`
	Entries    []Entry `json:"entries"`
}

// StoreOptions injects time and randomness. Zero fields use production values.
type StoreOptions struct {
	Clock func() time.Time
	Rand  io.Reader
}

func (o StoreOptions) clock() time.Time {
	if o.Clock != nil {
		return o.Clock()
	}
	return time.Now()
}

func (o StoreOptions) rand() io.Reader {
	if o.Rand != nil {
		return o.Rand
	}
	return defaultRand()
}

// Store is one durable session: a JSONC snapshot plus an append-only journal.
// It is not safe for concurrent use; the actor serializes calls.
type Store struct {
	path       string
	dir        string
	id         string
	cwd        string
	createdAt  string
	parent     *Parent
	generation int
	lastSeq    int64
	leafID     string
	entries    []Entry
	byID       map[string]Entry
	log        *os.File
	logPath    string
	lock       *fileLock
	clock      func() time.Time
	rand       io.Reader
	closed     bool
}

// ErrCorrupt reports an unreadable snapshot or journal record.
var ErrCorrupt = errors.New("sessions: corrupt session file")

// ErrLocked reports that another store holds the session lock.
var ErrLocked = errors.New("sessions: session is locked")

// ErrClosed reports a call on a closed store.
var ErrClosed = errors.New("sessions: store is closed")

// ErrEntryNotFound reports a rewind or fork target missing from the tree.
var ErrEntryNotFound = errors.New("sessions: entry not found")

// ErrInvalidTarget reports a rewind or fork target that is not a message.
var ErrInvalidTarget = errors.New("sessions: target is not a message entry")

// ErrSessionNotFound reports a session ID with no snapshot under root.
var ErrSessionNotFound = errors.New("sessions: session not found")

// CreateStore creates a session under root for cwd and opens its journal.
func CreateStore(root, cwd string, opts StoreOptions) (*Store, error) {
	if root == "" {
		return nil, fmt.Errorf("sessions: root is required")
	}
	absCWD, err := filepath.Abs(cwd)
	if err != nil {
		return nil, fmt.Errorf("sessions: resolve cwd: %w", err)
	}
	absCWD = filepath.Clean(absCWD)
	slug, err := WorkspaceSlug(absCWD)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, slug)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("sessions: create directory: %w", err)
	}
	id, err := newSessionID(opts.clock(), opts.rand())
	if err != nil {
		return nil, err
	}
	lock, err := acquireLock(filepath.Join(dir, id+".lock"))
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, id+".jsonc")
	doc := document{
		Version:    StoreVersion,
		ID:         id,
		Generation: 0,
		CWD:        absCWD,
		CreatedAt:  opts.clock().UTC().Format(time.RFC3339Nano),
		Entries:    []Entry{},
	}
	if err := writeSnapshot(path, &doc); err != nil {
		lock.release()
		return nil, err
	}
	s := &Store{
		path:      path,
		dir:       dir,
		id:        id,
		cwd:       absCWD,
		createdAt: doc.CreatedAt,
		byID:      make(map[string]Entry),
		clock:     opts.clock,
		rand:      opts.rand(),
		lock:      lock,
	}
	if err := s.openLog(0); err != nil {
		lock.release()
		return nil, err
	}
	return s, nil
}

// OpenStore opens an existing session by ID, replays its journal, and repairs
// a torn trailing line.
func OpenStore(root, sessionID string, opts StoreOptions) (*Store, error) {
	if sessionID == "" {
		return nil, fmt.Errorf("sessions: session id is required")
	}
	path, err := findSessionPath(root, sessionID)
	if err != nil {
		return nil, err
	}
	doc, err := readSnapshot(path)
	if err != nil {
		return nil, err
	}
	if doc.Version != StoreVersion {
		return nil, fmt.Errorf("%w: unsupported version %d", ErrCorrupt, doc.Version)
	}
	if doc.ID != sessionID {
		return nil, fmt.Errorf("%w: id %q does not match file %q", ErrCorrupt, doc.ID, sessionID)
	}
	dir := filepath.Dir(path)
	lock, err := acquireLock(filepath.Join(dir, sessionID+".lock"))
	if err != nil {
		return nil, err
	}
	s := &Store{
		path:       path,
		dir:        dir,
		id:         sessionID,
		cwd:        doc.CWD,
		createdAt:  doc.CreatedAt,
		parent:     doc.Parent,
		generation: doc.Generation,
		byID:       make(map[string]Entry, len(doc.Entries)),
		clock:      opts.clock,
		rand:       opts.rand(),
		lock:       lock,
	}
	for i := range doc.Entries {
		if err := s.apply(&doc.Entries[i]); err != nil {
			lock.release()
			return nil, err
		}
	}
	if s.lastSeq != doc.LastSeq || s.leafID != doc.LeafID {
		lock.release()
		return nil, fmt.Errorf("%w: snapshot header does not match entries", ErrCorrupt)
	}
	if err := s.replayLog(); err != nil {
		lock.release()
		return nil, err
	}
	if err := s.openLog(doc.Generation); err != nil {
		lock.release()
		return nil, err
	}
	return s, nil
}

func findSessionPath(root, sessionID string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(root, "*", sessionID+".jsonc"))
	if err != nil {
		return "", fmt.Errorf("sessions: find session: %w", err)
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("%w: %s", ErrSessionNotFound, sessionID)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("%w: session %s exists in multiple workspaces", ErrCorrupt, sessionID)
	}
}

func readSnapshot(path string) (document, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return document{}, fmt.Errorf("sessions: read snapshot: %w", err)
	}
	standard, err := hujson.Standardize(raw)
	if err != nil {
		return document{}, fmt.Errorf("%w: %w", ErrCorrupt, err)
	}
	var doc document
	if err := json.Unmarshal(standard, &doc); err != nil {
		return document{}, fmt.Errorf("%w: %w", ErrCorrupt, err)
	}
	if doc.Generation < 0 {
		return document{}, fmt.Errorf("%w: negative generation", ErrCorrupt)
	}
	return doc, nil
}

// ID returns the session's UUIDv7.
func (s *Store) ID() string { return s.id }

// Path returns the snapshot file path.
func (s *Store) Path() string { return s.path }

// Generation returns the current snapshot generation.
func (s *Store) Generation() int { return s.generation }

// Parent returns the fork origin, or nil for a root session.
func (s *Store) Parent() *Parent { return s.parent }

// LeafID returns the current leaf entry ID.
func (s *Store) LeafID() string { return s.leafID }

// Entries returns a copy of every entry in the tree.
func (s *Store) Entries() []Entry {
	entries := make([]Entry, len(s.entries))
	for i := range s.entries {
		entries[i] = cloneEntry(&s.entries[i])
	}
	return entries
}

// Transcript returns the messages along the path from the leaf to the root.
func (s *Store) Transcript() []transport.Message {
	var rev []transport.Message
	for id := s.leafID; id != ""; {
		e, ok := s.byID[id]
		if !ok {
			break
		}
		if e.Kind == KindMessage && e.Message != nil {
			rev = append(rev, *cloneMessage(e.Message))
		}
		id = e.ParentID
	}
	if len(rev) == 0 {
		return nil
	}
	messages := make([]transport.Message, len(rev))
	for i := range rev {
		messages[i] = rev[len(rev)-1-i]
	}
	return messages
}

// AppendMessage writes one message to the journal, then publishes it in memory.
func (s *Store) AppendMessage(msg *transport.Message, meta MessageMeta) (Entry, error) {
	if s.closed {
		return Entry{}, ErrClosed
	}
	entry, err := s.buildEntry(s.lastSeq+1, KindMessage, s.leafID, "")
	if err != nil {
		return Entry{}, err
	}
	entry.Message = normalizeMessage(msg)
	entry.Model = meta.Model
	entry.StopReason = meta.StopReason
	entry.Error = meta.Error
	entry.Usage = meta.Usage
	if err := validateMessage(&entry); err != nil {
		return Entry{}, err
	}
	if err := s.appendEntries(entry); err != nil {
		return Entry{}, err
	}
	if err := s.apply(&entry); err != nil {
		return Entry{}, err
	}
	return cloneEntry(&entry), nil
}

// Rewind appends a cursor that points the leaf at an earlier message.
func (s *Store) Rewind(entryID string) error {
	if s.closed {
		return ErrClosed
	}
	target, ok := s.byID[entryID]
	if !ok {
		return ErrEntryNotFound
	}
	if target.Kind != KindMessage {
		return ErrInvalidTarget
	}
	cursor, err := s.buildEntry(s.lastSeq+1, KindCursor, s.leafID, entryID)
	if err != nil {
		return err
	}
	if err := s.appendEntries(cursor); err != nil {
		return err
	}
	return s.apply(&cursor)
}

// Fork writes a new session containing only the path to entryID and links it
// to this session. The source store is unchanged.
func (s *Store) Fork(entryID string) (*Store, error) {
	if s.closed {
		return nil, ErrClosed
	}
	target, ok := s.byID[entryID]
	if !ok {
		return nil, ErrEntryNotFound
	}
	if target.Kind != KindMessage {
		return nil, ErrInvalidTarget
	}
	path := s.pathToLeaf(entryID)
	id, err := newSessionID(s.clock(), s.rand)
	if err != nil {
		return nil, err
	}
	lock, err := acquireLock(filepath.Join(s.dir, id+".lock"))
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, len(path))
	for i := range path {
		copied := cloneEntry(&path[i])
		copied.Seq = int64(i + 1)
		entries[i] = copied
	}
	forkPath := filepath.Join(s.dir, id+".jsonc")
	doc := document{
		Version:    StoreVersion,
		ID:         id,
		Generation: 0,
		CWD:        s.cwd,
		CreatedAt:  s.clock().UTC().Format(time.RFC3339Nano),
		Parent:     &Parent{SessionID: s.id, EntryID: entryID},
		LastSeq:    int64(len(entries)),
		LeafID:     entryID,
		Entries:    entries,
	}
	if err := writeSnapshot(forkPath, &doc); err != nil {
		lock.release()
		return nil, err
	}
	fork := &Store{
		path:      forkPath,
		dir:       s.dir,
		id:        id,
		cwd:       s.cwd,
		createdAt: doc.CreatedAt,
		parent:    doc.Parent,
		byID:      make(map[string]Entry, len(entries)),
		clock:     s.clock,
		rand:      s.rand,
		lock:      lock,
	}
	for i := range entries {
		if err := fork.apply(&entries[i]); err != nil {
			lock.release()
			return nil, err
		}
	}
	if err := fork.openLog(0); err != nil {
		lock.release()
		return nil, err
	}
	return fork, nil
}

// Compact rotates the journal: it writes a new snapshot generation holding the
// full tree, opens the next journal, then removes the old one.
func (s *Store) Compact() error {
	if s.closed {
		return ErrClosed
	}
	next := s.generation + 1
	doc := document{
		Version:    StoreVersion,
		ID:         s.id,
		Generation: next,
		CWD:        s.cwd,
		CreatedAt:  s.createdAt,
		Parent:     s.parent,
		LastSeq:    s.lastSeq,
		LeafID:     s.leafID,
		Entries:    append([]Entry(nil), s.entries...),
	}
	if err := writeSnapshot(s.path, &doc); err != nil {
		return err
	}
	newLogPath := logPath(s.dir, s.id, next)
	newLog, err := os.OpenFile(newLogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("sessions: open journal: %w", err)
	}
	if err := syncDir(s.dir); err != nil {
		_ = newLog.Close()
		return err
	}
	oldLog := s.log
	oldPath := s.logPath
	s.log = newLog
	s.logPath = newLogPath
	s.generation = next
	if oldLog != nil {
		_ = oldLog.Close()
	}
	if oldPath != "" {
		_ = os.Remove(oldPath)
	}
	return nil
}

// Close closes the journal and releases the session lock. It is idempotent.
func (s *Store) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	var err error
	if s.log != nil {
		if cerr := s.log.Close(); cerr != nil && !errors.Is(cerr, os.ErrClosed) {
			err = cerr
		}
	}
	if s.lock != nil {
		s.lock.release()
		s.lock = nil
	}
	return err
}

func normalizeMessage(msg *transport.Message) *transport.Message {
	copied := *msg
	if len(msg.ToolCalls) == 0 {
		return &copied
	}
	copied.ToolCalls = make([]transport.ToolCall, len(msg.ToolCalls))
	for i := range msg.ToolCalls {
		call := msg.ToolCalls[i]
		if len(call.Arguments) > 0 {
			if !json.Valid(call.Arguments) {
				if call.ArgumentsError == "" {
					call.ArgumentsError = "invalid tool call arguments"
				}
				call.Arguments = json.RawMessage(`{}`)
			} else {
				call.Arguments = append(json.RawMessage(nil), call.Arguments...)
			}
		}
		copied.ToolCalls[i] = call
	}
	return &copied
}

func cloneUsage(u *transport.Usage) *transport.Usage {
	if u == nil {
		return nil
	}
	copied := *u
	if u.CacheWrite1h != nil {
		value := *u.CacheWrite1h
		copied.CacheWrite1h = &value
	}
	if u.Reasoning != nil {
		value := *u.Reasoning
		copied.Reasoning = &value
	}
	return &copied
}

func cloneMessage(m *transport.Message) *transport.Message {
	if m == nil {
		return nil
	}
	copied := *m
	if m.ToolCalls != nil {
		copied.ToolCalls = make([]transport.ToolCall, len(m.ToolCalls))
		for i, call := range m.ToolCalls {
			copied.ToolCalls[i] = call
			if call.Arguments != nil {
				copied.ToolCalls[i].Arguments = append(json.RawMessage(nil), call.Arguments...)
			}
		}
	}
	return &copied
}

func cloneEntry(e *Entry) Entry {
	copied := *e
	copied.Message = cloneMessage(e.Message)
	copied.Usage = cloneUsage(e.Usage)
	return copied
}

func (s *Store) buildEntry(seq int64, kind EntryKind, parentID, target string) (Entry, error) {
	id, err := newEntryID(s.rand)
	if err != nil {
		return Entry{}, err
	}
	return Entry{
		ID:       id,
		Seq:      seq,
		ParentID: parentID,
		Kind:     kind,
		Time:     s.clock().UTC().Format(time.RFC3339Nano),
		Target:   target,
	}, nil
}

func (s *Store) appendEntries(entries ...Entry) error {
	var buf bytes.Buffer
	for i := range entries {
		line, err := json.Marshal(&entries[i])
		if err != nil {
			return fmt.Errorf("sessions: encode entry: %w", err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	if _, err := s.log.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("sessions: write journal: %w", err)
	}
	if err := s.log.Sync(); err != nil {
		return fmt.Errorf("sessions: sync journal: %w", err)
	}
	return nil
}

func (s *Store) apply(e *Entry) error {
	if e.ID == "" {
		return fmt.Errorf("%w: empty entry id", ErrCorrupt)
	}
	if _, exists := s.byID[e.ID]; exists {
		return fmt.Errorf("%w: duplicate entry id %q", ErrCorrupt, e.ID)
	}
	if e.Seq != s.lastSeq+1 {
		return fmt.Errorf("%w: entry %q seq %d, want %d", ErrCorrupt, e.ID, e.Seq, s.lastSeq+1)
	}
	if e.ParentID != "" {
		if _, ok := s.byID[e.ParentID]; !ok {
			return fmt.Errorf("%w: entry %q has unknown parent %q", ErrCorrupt, e.ID, e.ParentID)
		}
	}
	switch e.Kind {
	case KindMessage:
		if err := validateMessage(e); err != nil {
			return err
		}
		s.leafID = e.ID
	case KindCursor:
		target, ok := s.byID[e.Target]
		if !ok || target.Kind != KindMessage {
			return fmt.Errorf("%w: cursor %q targets %q", ErrCorrupt, e.ID, e.Target)
		}
		s.leafID = e.Target
	default:
		return fmt.Errorf("%w: entry %q has kind %q", ErrCorrupt, e.ID, e.Kind)
	}
	s.entries = append(s.entries, *e)
	s.byID[e.ID] = *e
	s.lastSeq = e.Seq
	return nil
}

func validateMessage(e *Entry) error {
	if e.Message == nil {
		return fmt.Errorf("%w: entry %q has no message", ErrCorrupt, e.ID)
	}
	switch e.Message.Role {
	case transport.RoleUser, transport.RoleAssistant:
	case transport.RoleTool:
		if e.Message.ToolCallID == "" || e.Message.ToolName == "" {
			return fmt.Errorf("%w: tool entry %q missing call id or name", ErrCorrupt, e.ID)
		}
	default:
		return fmt.Errorf("%w: entry %q has role %q", ErrCorrupt, e.ID, e.Message.Role)
	}
	for _, call := range e.Message.ToolCalls {
		if call.ID == "" || call.Name == "" {
			return fmt.Errorf("%w: entry %q has tool call without id or name", ErrCorrupt, e.ID)
		}
		if len(call.Arguments) > 0 && !json.Valid(call.Arguments) {
			return fmt.Errorf("%w: entry %q has invalid tool arguments", ErrCorrupt, e.ID)
		}
	}
	return nil
}

func (s *Store) pathToLeaf(leafID string) []Entry {
	var rev []Entry
	for id := leafID; id != ""; {
		e, ok := s.byID[id]
		if !ok {
			break
		}
		if e.Kind == KindMessage {
			rev = append(rev, e)
		}
		id = e.ParentID
	}
	path := make([]Entry, len(rev))
	for i := range rev {
		path[i] = rev[len(rev)-1-i]
	}
	return path
}

func (s *Store) replayLog() error {
	path := logPath(s.dir, s.id, s.generation)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("sessions: read journal: %w", err)
	}
	good := 0
	for off := 0; off < len(data); {
		end := bytes.IndexByte(data[off:], '\n')
		if end < 0 {
			break
		}
		line := data[off : off+end]
		off += end + 1
		good = off
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return fmt.Errorf("%w: journal line: %w", ErrCorrupt, err)
		}
		if e.Seq <= s.lastSeq {
			continue
		}
		if err := s.apply(&e); err != nil {
			return err
		}
	}
	if good < len(data) {
		if err := os.Truncate(path, int64(good)); err != nil {
			return fmt.Errorf("sessions: truncate journal: %w", err)
		}
	}
	return nil
}

func (s *Store) openLog(generation int) error {
	path := logPath(s.dir, s.id, generation)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("sessions: open journal: %w", err)
	}
	s.log = f
	s.logPath = path
	s.generation = generation
	return nil
}

func logPath(dir, id string, generation int) string {
	return filepath.Join(dir, fmt.Sprintf("%s.g%d.log", id, generation))
}

func writeSnapshot(path string, doc *document) error {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("sessions: encode snapshot: %w", err)
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("sessions: write snapshot: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("sessions: write snapshot: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("sessions: sync snapshot: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("sessions: close snapshot: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("sessions: replace snapshot: %w", err)
	}
	return syncDir(filepath.Dir(path))
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("sessions: open directory: %w", err)
	}
	defer f.Close()
	if err := f.Sync(); err != nil {
		return fmt.Errorf("sessions: sync directory: %w", err)
	}
	return nil
}
