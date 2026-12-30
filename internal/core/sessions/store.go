package sessions

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tailscale/hujson"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/util/resolve"
)

const (
	lockFileName    = "session.lock"
	sessionMetaKind = "ox.session"
)

// DefaultRoot returns ~/.ox/sessions.
func DefaultRoot() (string, error) {
	resolver, err := resolve.Default()
	if err != nil {
		return "", err
	}
	return resolver.SessionsDir(), nil
}

// StoreOptions injects time and randomness and selects storage durability.
type StoreOptions struct {
	Clock    func() time.Time
	Rand     io.Reader
	ID       string
	Fsync    bool
	ReadOnly bool
	// ParentSessionID is the session that spawned this one, empty for a root
	// session. It names a session ID, unlike the fork lineage ParentSession.
	ParentSessionID string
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

type messageData struct {
	Timestamp  string              `json:"timestamp,omitempty"`
	Model      string              `json:"model,omitempty"`
	StopReason protocol.StopReason `json:"stopReason,omitempty"`
	Error      string              `json:"error,omitempty"`
	Usage      *protocol.Usage     `json:"usage,omitempty"`
	ThinkingMs int64               `json:"thinkingMs,omitempty"`
	ToolMs     int64               `json:"toolMs,omitempty"`
	TurnMs     int64               `json:"turnMs,omitempty"`
	// Level and Text carry a notice entry's tone and message.
	Level string `json:"level,omitempty"`
	Text  string `json:"text,omitempty"`
}

var sessionMetaDefinition = &DocDefinition{
	Kind:    sessionMetaKind,
	Version: 1,
	Scope:   "session",
	Initial: func(any) (JSONObject, error) { return JSONObject{}, nil },
}

// Store is one durable session directory with a root conversation.
type Store struct {
	root      string
	dir       string
	path      string
	id        string
	cwd       string
	createdAt string
	parent    string
	// parentSessionID is the session that spawned this one, empty for a root.
	parentSessionID string
	title           string
	// titled reports whether the meta doc carries a title key, even an empty
	// one, so a cleared title stays cleared instead of reverting to the first
	// prompt.
	titled bool
	model  string
	effort string

	storage Storage
	session *Session
	lock    *fileLock
	opts    StoreOptions

	conversationID ConversationID
	pending        []pendingMessage
	pendingMu      spinLock
}

type pendingMessage struct {
	message protocol.Message
	meta    MessageMeta
	// notice is set for a staged notice entry; message and meta stay zero.
	notice *pendingNotice
}

type pendingNotice struct {
	level string
	text  string
}

var emptyMeta = MessageMeta{}

// CreateStore creates a new durable session under root for cwd.
func CreateStore(root, cwd string, opts StoreOptions) (*Store, error) {
	if root == "" {
		return nil, newError(msgRootRequired)
	}
	if opts.ReadOnly {
		return nil, newError(msgCannotCreateReadOnly, ErrReadOnly)
	}
	absCWD, err := filepath.Abs(cwd)
	if err != nil {
		return nil, newError(msgResolveCWD, err)
	}
	absCWD = filepath.Clean(absCWD)
	slug, err := WorkspaceSlug(absCWD)
	if err != nil {
		return nil, err
	}
	now := opts.clock()
	id := opts.ID
	if id == "" {
		var err error
		id, err = newSessionID(now, opts.rand())
		if err != nil {
			return nil, err
		}
	}
	createdAt := now.UTC().Format(time.RFC3339Nano)
	base := filepath.Join(root, slug, sessionDirName(createdAt, id))
	if err := os.MkdirAll(filepath.Dir(base), 0o700); err != nil {
		return nil, newError(msgCreateWorkspaceDir, err)
	}
	if err := os.Mkdir(base, 0o700); err != nil {
		return nil, newError(msgCreateSessionDir, err)
	}
	lock, err := acquireLock(filepath.Join(base, lockFileName))
	if err != nil {
		return nil, err
	}
	storage, err := OpenJSONL(base, JSONLOptions{Fsync: opts.Fsync})
	if err != nil {
		lock.release()
		return nil, err
	}
	store := &Store{
		root:            root,
		dir:             base,
		path:            filepath.Join(base, mainFileName),
		id:              id,
		cwd:             absCWD,
		createdAt:       createdAt,
		parentSessionID: opts.ParentSessionID,
		storage:         storage,
		session:         NewSession(storage, SessionOptions{Now: opts.clock}),
		lock:            lock,
		opts:            opts,
		conversationID:  RootConversationID,
	}
	err = store.session.Commit(context.Background(), func(tx *Tx) error {
		if _, err := tx.CreateRootConversation(); err != nil {
			return err
		}
		doc, err := tx.SessionDoc(sessionMetaDefinition, "", nil)
		if err != nil {
			return err
		}
		doc.Value["id"] = id
		doc.Value["cwd"] = absCWD
		doc.Value["createdAt"] = createdAt
		doc.Value["conversationId"] = float64(RootConversationID)
		if opts.ParentSessionID != "" {
			doc.Value["parentSessionId"] = opts.ParentSessionID
		}
		return nil
	})
	if err != nil {
		_ = store.session.Close(context.Background())
		lock.release()
		return nil, err
	}
	storeLog.Infof("create session=%s cwd=%s", id, absCWD)
	return store, nil
}

// CreateMemoryStore creates a session that lives only in memory: it has a
// generated session ID and the same session document as a durable store, but
// writes nothing to disk and is released when Close runs.
func CreateMemoryStore(cwd string, opts StoreOptions) (*Store, error) {
	absCWD, err := filepath.Abs(cwd)
	if err != nil {
		return nil, newError(msgResolveCWD, err)
	}
	absCWD = filepath.Clean(absCWD)
	now := opts.clock()
	id := opts.ID
	if id == "" {
		var err error
		id, err = newSessionID(now, opts.rand())
		if err != nil {
			return nil, err
		}
	}
	createdAt := now.UTC().Format(time.RFC3339Nano)
	storage := NewMemoryStorage()
	store := &Store{
		id:              id,
		cwd:             absCWD,
		createdAt:       createdAt,
		parentSessionID: opts.ParentSessionID,
		storage:         storage,
		session:         NewSession(storage, SessionOptions{Now: opts.clock}),
		opts:            opts,
		conversationID:  RootConversationID,
	}
	err = store.session.Commit(context.Background(), func(tx *Tx) error {
		if _, err := tx.CreateRootConversation(); err != nil {
			return err
		}
		doc, err := tx.SessionDoc(sessionMetaDefinition, "", nil)
		if err != nil {
			return err
		}
		doc.Value["id"] = id
		doc.Value["cwd"] = absCWD
		doc.Value["createdAt"] = createdAt
		doc.Value["conversationId"] = float64(RootConversationID)
		return nil
	})
	if err != nil {
		_ = store.session.Close(context.Background())
		return nil, err
	}
	storeLog.Infof("create memory session=%s cwd=%s", id, absCWD)
	return store, nil
}

// OpenStore opens an existing session by ID and the requested access mode.
func OpenStore(root, sessionID string, opts StoreOptions) (*Store, error) {
	if sessionID == "" {
		return nil, newError(msgSessionIDRequired)
	}
	dir, legacyPath, err := findSessionDir(root, sessionID)
	if err != nil {
		return nil, err
	}
	if dir == "" && legacyPath != "" {
		if opts.ReadOnly {
			return nil, newError(msgLegacyReadOnly, sessionID)
		}
		migrated, err := migrateLegacySession(root, legacyPath, opts)
		if err != nil {
			return nil, err
		}
		dir = migrated
	}
	var lock *fileLock
	if !opts.ReadOnly {
		lock, err = acquireLock(filepath.Join(dir, lockFileName))
		if err != nil {
			return nil, err
		}
	}
	storage, err := OpenJSONL(dir, JSONLOptions{Fsync: opts.Fsync, ReadOnly: opts.ReadOnly})
	if err != nil {
		if lock != nil {
			lock.release()
		}
		return nil, err
	}
	session := NewSession(storage, SessionOptions{Now: opts.clock})
	store := &Store{
		root:           root,
		dir:            dir,
		path:           filepath.Join(dir, mainFileName),
		id:             sessionID,
		storage:        storage,
		session:        session,
		lock:           lock,
		opts:           opts,
		conversationID: RootConversationID,
	}
	meta, err := store.readMeta()
	if err != nil {
		_ = session.Close(context.Background())
		if lock != nil {
			lock.release()
		}
		return nil, err
	}
	if meta["id"] != nil && meta["id"] != sessionID {
		_ = session.Close(context.Background())
		if lock != nil {
			lock.release()
		}
		return nil, newError(msgIDMismatch, ErrCorrupt, meta["id"], sessionID)
	}
	store.applyMeta(meta)
	storeLog.Infof("open session=%s cwd=%s read_only=%t", store.id, store.cwd, opts.ReadOnly)
	return store, nil
}

// applyMeta loads the session meta doc into the store's fields. An absent key
// leaves its field alone, so a session written before a key existed still opens.
func (s *Store) applyMeta(meta JSONObject) {
	if value, ok := meta["cwd"].(string); ok {
		s.cwd = value
	}
	if value, ok := meta["createdAt"].(string); ok {
		s.createdAt = value
	}
	if value, ok := meta["parentSession"].(string); ok {
		s.parent = value
	}
	if value, ok := meta["parentSessionId"].(string); ok {
		s.parentSessionID = value
	}
	if value, ok := meta["model"].(string); ok {
		s.model = value
	}
	if value, ok := meta["effort"].(string); ok {
		s.effort = value
	}
	if value, ok := meta["title"]; ok {
		s.titled = true
		if text, ok := value.(string); ok {
			s.title = text
		}
	}

	if value, ok := meta["conversationId"]; ok {
		switch typed := value.(type) {
		case json.Number:
			idValue, err := strconv.ParseUint(typed.String(), 10, 64)
			if err == nil && idValue > 0 {
				s.conversationID = ConversationID(idValue)
			}
		case float64:
			if typed > 0 {
				s.conversationID = ConversationID(uint64(typed))
			}
		}
	}
}

func (s *Store) readMeta() (JSONObject, error) {
	document, err := s.session.Snapshot(context.Background(), sessionMetaDefinition, DocAddress{
		Kind:  sessionMetaKind,
		Scope: DocumentScope{Kind: "session"},
	})
	if err != nil {
		return nil, err
	}
	if document == nil {
		return JSONObject{}, nil
	}
	return document, nil
}

func sessionDirName(timestamp, sessionID string) string {
	fileTimestamp := strings.NewReplacer(":", "-", ".", "-").Replace(timestamp)
	return "session-" + fileTimestamp + "_" + sessionID
}

func findSessionDir(root, sessionID string) (dir, legacyPath string, err error) {
	dirMatches, err := filepath.Glob(filepath.Join(root, "*", "session-*_"+sessionID))
	if err != nil {
		return "", "", newError(msgFindSession, err)
	}
	var dirs []string
	for _, match := range dirMatches {
		if info, statErr := os.Stat(match); statErr == nil && info.IsDir() {
			if _, mainErr := os.Stat(filepath.Join(match, mainFileName)); mainErr == nil {
				dirs = append(dirs, match)
			}
		}
	}
	if len(dirs) > 1 {
		return "", "", newError(msgSessionMultipleWorkspaces, ErrCorrupt, sessionID)
	}
	if len(dirs) == 1 {
		return dirs[0], "", nil
	}
	legacyMatches, err := filepath.Glob(filepath.Join(root, "*", "*_"+sessionID+".jsonc"))
	if err != nil {
		return "", "", newError(msgFindSession, err)
	}
	switch len(legacyMatches) {
	case 0:
		return "", "", newError(msgSessionNotFound, ErrSessionNotFound, sessionID)
	case 1:
		return "", legacyMatches[0], nil
	default:
		return "", "", newError(msgSessionMultipleWorkspaces, ErrCorrupt, sessionID)
	}
}

// ID returns the session's UUIDv7.
func (s *Store) ID() string { return s.id }

// Path returns the session's main.jsonl path.
func (s *Store) Path() string { return s.path }

// Dir returns the session directory.
func (s *Store) Dir() string { return s.dir }

// CWD returns the session working directory.
func (s *Store) CWD() string { return s.cwd }

// CreatedAt returns the session creation timestamp.
func (s *Store) CreatedAt() string { return s.createdAt }

// ParentSession returns the forked-from session path, or "".
func (s *Store) ParentSession() string { return s.parent }

// ParentSessionID returns the session that spawned this one, or "" for a root
// session.
func (s *Store) ParentSessionID() string { return s.parentSessionID }

// ConversationID returns the active conversation identity.
func (s *Store) ConversationID() ConversationID { return s.conversationID }

// Session exposes the durable session kernel.
func (s *Store) Session() *Session { return s.session }

// Storage exposes the durable storage backend.
func (s *Store) Storage() Storage { return s.storage }

// Close closes storage and releases the exclusive lock.
func (s *Store) Close() error {
	err := s.session.Close(context.Background())
	if s.lock != nil {
		s.lock.release()
		s.lock = nil
	}
	storeLog.Infof("close session=%s err=%v", s.id, err)
	return err
}

// AppendMessage commits one message entry immediately.
func (s *Store) AppendMessage(message *protocol.Message, meta *MessageMeta) (Entry, error) {
	if meta == nil {
		meta = &emptyMeta
	}
	entry, err := s.appendMessage(message, meta)
	if err != nil {
		return Entry{}, err
	}
	return entryProjection(&entry), nil
}

func (s *Store) appendMessage(message *protocol.Message, meta *MessageMeta) (EntryRecord, error) {
	if message == nil {
		return EntryRecord{}, newError(msgMessageRequired)
	}
	normalized := normalizeMessage(message)
	if err := validateTransportMessage(normalized); err != nil {
		return EntryRecord{}, err
	}
	data := s.encodeMessageData(meta)
	var record EntryRecord
	err := s.session.Commit(context.Background(), func(tx *Tx) error {
		appended, err := tx.AppendEntry(s.conversationID, &EntryDraft{
			Kind:  "message",
			Model: []protocol.Message{*normalized},
			Data:  data,
		})
		if err != nil {
			return err
		}
		record = *appended
		return s.recordUsageMeta(tx, normalized, meta)
	})
	if err != nil {
		return EntryRecord{}, err
	}
	s.adoptTitle(normalized)
	return record, nil
}

// StageMessage buffers one message for the next CommitTurn. Nothing is written
// until CommitTurn, so a crash or DiscardTurn leaves the session unchanged.
func (s *Store) StageMessage(message *protocol.Message, meta *MessageMeta) (Entry, error) {
	if meta == nil {
		meta = &emptyMeta
	}
	if message == nil {
		return Entry{}, newError(msgMessageRequired)
	}
	normalized := normalizeMessage(message)
	if err := validateTransportMessage(normalized); err != nil {
		return Entry{}, err
	}
	s.pendingMu.Lock()
	s.pending = append(s.pending, pendingMessage{message: *normalized, meta: *meta})
	s.pendingMu.Unlock()
	storeLog.Debugf("stage session=%s role=%s", s.id, normalized.Role)
	copied := cloneMessages([]protocol.Message{*normalized})[0]
	return Entry{
		Type:       KindMessage,
		Message:    &copied,
		Model:      meta.Model,
		StopReason: meta.StopReason,
		Error:      meta.Error,
		Usage:      cloneUsagePointer(meta.Usage),
		ThinkingMs: meta.ThinkingMs,
		ToolMs:     meta.ToolMs,
		TurnMs:     meta.TurnMs,
	}, nil
}

// StageNotice buffers one notice entry for the next CommitTurn, so a notice
// such as an abort is persisted atomically with the turn's messages.
func (s *Store) StageNotice(level, text string) (Entry, error) {
	s.pendingMu.Lock()
	s.pending = append(s.pending, pendingMessage{notice: &pendingNotice{level: level, text: text}})
	s.pendingMu.Unlock()
	return Entry{Type: KindNotice, Level: level, Text: text}, nil
}

// StageTurnDuration records how long the pending turn has run so far on its
// last staged message. The next CommitTurn persists it as the turn's total;
// a call with nothing staged does nothing.
func (s *Store) StageTurnDuration(ms int64) {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	if n := len(s.pending); n > 0 {
		s.pending[n-1].meta.TurnMs = ms
	}
}

// CommitTurn commits every staged message as one atomic batch.
func (s *Store) CommitTurn() error {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	if len(s.pending) == 0 {
		return nil
	}
	storeLog.Infof("commit turn session=%s messages=%d", s.id, len(s.pending))
	pending := append([]pendingMessage(nil), s.pending...)
	if err := s.session.Commit(context.Background(), func(tx *Tx) error {
		for i := range pending {
			if notice := pending[i].notice; notice != nil {
				if _, err := tx.AppendEntry(s.conversationID, &EntryDraft{
					Kind: string(KindNotice),
					Data: s.encodeNoticeData(notice.level, notice.text),
				}); err != nil {
					return err
				}
				continue
			}
			message := pending[i].message
			if err := validateTransportMessage(&message); err != nil {
				return err
			}
			if _, err := tx.AppendEntry(s.conversationID, &EntryDraft{
				Kind:  "message",
				Model: []protocol.Message{message},
				Data:  s.encodeMessageData(&pending[i].meta),
			}); err != nil {
				return err
			}
			if err := s.recordUsageMeta(tx, &message, &pending[i].meta); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		storeLog.Errorf("commit turn session=%s failed: %v", s.id, err)
		return err
	}
	for i := range pending {
		if pending[i].notice == nil {
			s.adoptTitle(&pending[i].message)
		}
	}
	s.pending = nil
	storeLog.Debugf("commit turn session=%s done", s.id)
	return nil
}

// DiscardTurn drops staged messages, restoring the pre-turn state.
func (s *Store) DiscardTurn() error {
	s.pendingMu.Lock()
	dropped := len(s.pending)
	s.pending = nil
	s.pendingMu.Unlock()
	storeLog.Infof("discard turn session=%s messages=%d", s.id, dropped)
	return nil
}

// LiveEntries returns the committed entries followed by the staged messages of
// the turn in progress. A client attaching mid-turn can replay rows that are
// buffered until CommitTurn without persisting them early.
func (s *Store) LiveEntries() []Entry {
	return s.withPending(s.Entries())
}

// ActiveLiveEntries is LiveEntries scoped to the active context: the newest
// compaction marker first, then every later entry, then the staged turn rows.
// A resumed screen replays these so a compaction renders as its compact row
// and the superseded history stays off screen.
func (s *Store) ActiveLiveEntries() []Entry {
	records, err := s.activeEntries()
	if err != nil {
		return nil
	}
	entries := make([]Entry, 0, len(records))
	for _, record := range records {
		entries = append(entries, entryProjection(&record))
	}
	return s.withPending(entries)
}

// withPending appends the staged turn rows to committed entries.
func (s *Store) withPending(entries []Entry) []Entry {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	for i := range s.pending {
		if notice := s.pending[i].notice; notice != nil {
			entries = append(entries, Entry{Type: KindNotice, Level: notice.level, Text: notice.text})
			continue
		}
		message := s.pending[i].message
		meta := s.pending[i].meta
		copied := cloneMessages([]protocol.Message{message})[0]
		entries = append(entries, Entry{
			Type:       KindMessage,
			Message:    &copied,
			Model:      meta.Model,
			StopReason: meta.StopReason,
			Error:      meta.Error,
			Usage:      cloneUsagePointer(meta.Usage),
			ThinkingMs: meta.ThinkingMs,
			ToolMs:     meta.ToolMs,
			TurnMs:     meta.TurnMs,
		})
	}
	return entries
}

// Entries returns all visible committed entries of the active conversation.
func (s *Store) Entries() []Entry {
	records, err := s.visibleEntries()
	if err != nil {
		return nil
	}
	entries := make([]Entry, 0, len(records))
	for _, record := range records {
		entries = append(entries, entryProjection(&record))
	}
	return entries
}

// Transcript returns the model messages of the active context.
func (s *Store) Transcript() []protocol.Message {
	messages, err := s.contextMessages()
	if err != nil {
		return nil
	}
	return messages
}

func (s *Store) visibleEntries() ([]EntryRecord, error) {
	var values []EntryRecord
	var cursor *Cursor
	for {
		page, err := s.storage.ScanEntries(context.Background(), EntryQuery{
			ConversationID: s.conversationID,
			Order:          Ascending,
		}, 256, cursor)
		if err != nil {
			return nil, err
		}
		values = append(values, page.Items...)
		if page.Next == nil {
			break
		}
		cursor = page.Next
	}
	return values, nil
}

func (s *Store) contextMessages() ([]protocol.Message, error) {
	marker, err := s.storage.FindLatestHeadMarker(context.Background(), s.conversationID, nil)
	if err != nil {
		return nil, err
	}
	var entries []EntryRecord
	if marker == nil {
		entries, err = s.visibleEntries()
		if err != nil {
			return nil, err
		}
	} else {
		query := EntryQuery{ConversationID: s.conversationID, MinEntryID: marker.Head, Order: Ascending}
		var pageEntries []EntryRecord
		var cursor *Cursor
		for {
			page, scanErr := s.storage.ScanEntries(context.Background(), query, 256, cursor)
			if scanErr != nil {
				return nil, scanErr
			}
			pageEntries = append(pageEntries, page.Items...)
			if page.Next == nil {
				break
			}
			cursor = page.Next
		}
		active := make([]EntryRecord, 0, len(pageEntries))
		active = append(active, *marker)
		for _, entry := range pageEntries {
			if entry.Head == nil {
				active = append(active, entry)
			}
		}
		entries = active
	}
	edits := map[EntryID]ContextEdit{}
	for _, entry := range entries {
		for _, edit := range entry.Edits {
			edits[edit.Target] = edit
		}
	}
	var messages []protocol.Message
	for _, entry := range entries {
		if edit, ok := edits[entry.ID]; ok {
			switch edit.Action {
			case "omit":
				continue
			case "replace":
				messages = append(messages, cloneMessages(edit.Messages)...)
				continue
			}
		}
		messages = append(messages, cloneMessages(entry.Model)...)
	}
	return messages, nil
}

// LeafID returns the newest visible entry ID of the active conversation.
func (s *Store) LeafID() string {
	page, err := s.storage.ScanEntries(context.Background(), EntryQuery{
		ConversationID: s.conversationID,
		Order:          Descending,
	}, 1, nil)
	if err != nil || len(page.Items) == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(page.Items[0].ID), 10)
}

// Rewind forks the active conversation at one visible entry and makes the fork
// active. The next append becomes a child of that point; the old branch stays.
func (s *Store) Rewind(entryID string) error {
	idValue, err := strconv.ParseUint(entryID, 10, 64)
	if err != nil {
		return ErrEntryNotFound
	}
	at := EntryID(idValue)
	stored, err := s.storage.VisibleEntry(context.Background(), s.conversationID, at)
	if err != nil {
		return err
	}
	if stored == nil {
		return ErrEntryNotFound
	}
	var childID ConversationID
	if err := s.session.Commit(context.Background(), func(tx *Tx) error {
		child, err := tx.ForkConversation(s.conversationID, at, ConversationOwnership{Kind: "ownerless"})
		if err != nil {
			return err
		}
		childID = child.ID
		return s.updateMetaConversation(tx, child.ID)
	}); err != nil {
		return err
	}
	s.conversationID = childID
	return nil
}

func (s *Store) updateMetaConversation(tx *Tx, conversationID ConversationID) error {
	doc, err := tx.SessionDoc(sessionMetaDefinition, "", nil)
	if err != nil {
		return err
	}
	if doc.Value == nil {
		doc.Value = JSONObject{}
	}
	doc.Value["conversationId"] = float64(conversationID)
	return nil
}

// Fork creates a new session with the visible history up to entryID.
func (s *Store) Fork(entryID string) (*Store, error) {
	s.pendingMu.Lock()
	active := len(s.pending) > 0
	s.pendingMu.Unlock()
	if active {
		return nil, ErrTurnActive
	}
	idValue, err := strconv.ParseUint(entryID, 10, 64)
	if err != nil {
		return nil, ErrEntryNotFound
	}
	at := EntryID(idValue)
	target, err := s.storage.VisibleEntry(context.Background(), s.conversationID, at)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, ErrEntryNotFound
	}
	records, err := s.visibleEntries()
	if err != nil {
		return nil, err
	}
	path := make([]EntryRecord, 0, len(records))
	for _, record := range records {
		path = append(path, record)
		if record.ID == at {
			break
		}
	}
	fork, err := createForkStore(s, path)
	if err != nil {
		return nil, err
	}
	return fork, nil
}

func createForkStore(source *Store, path []EntryRecord) (*Store, error) {
	now := source.opts.clock()
	id, err := newSessionID(now, source.opts.rand())
	if err != nil {
		return nil, err
	}
	createdAt := now.UTC().Format(time.RFC3339Nano)
	slug, err := WorkspaceSlug(source.cwd)
	if err != nil {
		return nil, err
	}
	base := filepath.Join(source.root, slug, sessionDirName(createdAt, id))
	if err := os.MkdirAll(filepath.Dir(base), 0o700); err != nil {
		return nil, err
	}
	if err := os.Mkdir(base, 0o700); err != nil {
		return nil, err
	}
	lock, err := acquireLock(filepath.Join(base, lockFileName))
	if err != nil {
		return nil, err
	}
	storage, err := OpenJSONL(base, JSONLOptions{Fsync: source.opts.Fsync})
	if err != nil {
		lock.release()
		return nil, err
	}
	fork := &Store{
		root:           source.root,
		dir:            base,
		path:           filepath.Join(base, mainFileName),
		id:             id,
		cwd:            source.cwd,
		createdAt:      createdAt,
		parent:         source.path,
		title:          source.title,
		titled:         source.titled,
		model:          source.model,
		effort:         source.effort,
		storage:        storage,
		session:        NewSession(storage, SessionOptions{Now: source.opts.clock}),
		lock:           lock,
		opts:           source.opts,
		conversationID: RootConversationID,
	}
	err = fork.session.Commit(context.Background(), func(tx *Tx) error {
		if _, err := tx.CreateRootConversation(); err != nil {
			return err
		}
		idMap := map[EntryID]EntryID{}
		for _, old := range path {
			draft := EntryDraft{Kind: old.Kind, Model: cloneMessages(old.Model), Data: cloneRaw(old.Data)}
			if old.Head != nil {
				if *old.Head == old.ID {
					draft.HeadSelf = true
				} else if mapped, ok := idMap[*old.Head]; ok {
					draft.Head = &mapped
				}
			}
			if len(old.Edits) > 0 {
				for _, edit := range old.Edits {
					if mapped, ok := idMap[edit.Target]; ok {
						draft.Edits = append(draft.Edits, ContextEdit{Target: mapped, Action: edit.Action, Messages: cloneMessages(edit.Messages)})
					}
				}
			}
			appended, err := tx.AppendEntry(RootConversationID, &draft)
			if err != nil {
				return err
			}
			idMap[old.ID] = appended.ID
		}
		doc, err := tx.SessionDoc(sessionMetaDefinition, "", nil)
		if err != nil {
			return err
		}
		doc.Value["id"] = id
		doc.Value["cwd"] = source.cwd
		doc.Value["createdAt"] = createdAt
		doc.Value["parentSession"] = source.path
		doc.Value["conversationId"] = float64(RootConversationID)
		if source.model != "" {
			doc.Value["model"] = source.model
		}
		if source.effort != "" {
			doc.Value["effort"] = source.effort
		}
		if source.titled {
			doc.Value["title"] = source.title
		}
		// The fork owns only the entries it copied, so it records totals
		// computed from those entries instead of inheriting the source spend.
		applyUsageMeta(doc.Value, forkTotals(path))
		return nil
	})
	if err != nil {
		_ = fork.session.Close(context.Background())
		lock.release()
		return nil, err
	}
	return fork, nil
}

// List returns session summaries under root ordered oldest first.
func List(root string) ([]Summary, error) {
	matches, err := filepath.Glob(filepath.Join(root, "*", "session-*"))
	if err != nil {
		return nil, err
	}
	summaries := make([]Summary, 0, len(matches))
	for _, dir := range matches {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		base := filepath.Base(dir)
		underscore := strings.LastIndexByte(base, '_')
		if underscore < 0 {
			continue
		}
		id := base[underscore+1:]
		store, err := OpenStoreReadOnly(dir, id)
		if err != nil {
			continue
		}
		summary := Summary{
			ID:        store.id,
			Path:      store.path,
			CWD:       store.cwd,
			CreatedAt: store.createdAt,
			Parent:    store.parent,
			Model:     store.model,
			Effort:    store.effort,
		}
		entries, _ := store.visibleEntries()
		summary.Entries = len(entries)
		summary.Title = store.title
		if !store.titled {
			summary.Title = firstPromptTitle(entries)
		}
		for i := len(entries) - 1; i >= 0; i-- {
			if len(entries[i].Model) > 0 && entries[i].Model[0].Role == protocol.RoleUser {
				summary.Preview = entries[i].Model[0].Text
				break
			}
		}
		for _, record := range entries {
			if len(record.Model) > 0 && record.Model[0].Role == protocol.RoleUser {
				summary.Turns++
			}
		}
		summary.UpdatedAt = store.lastActivity(entries)
		_ = store.Close()
		summaries = append(summaries, summary)
	}
	sort.Slice(summaries, func(i, j int) bool { return summaries[i].CreatedAt < summaries[j].CreatedAt })
	return summaries, nil
}

// Summary describes one session for listing.
type Summary struct {
	ID        string
	Path      string
	CWD       string
	CreatedAt string
	// UpdatedAt is the newest entry timestamp, falling back to CreatedAt.
	UpdatedAt string
	Parent    string
	Entries   int
	// Turns counts the user messages in the session.
	Turns int
	// Model and Effort are the session's saved overrides, empty when the
	// session followed the configured defaults.
	Model  string
	Effort string
	// Title is the stored title, or one derived from the first prompt for a
	// session that predates titles.
	Title   string
	Preview string
}

// firstPromptTitle derives a title from the oldest visible user message, for
// a session written before titles were stored in the meta doc.
func firstPromptTitle(entries []EntryRecord) string {
	for i := range entries {
		if len(entries[i].Model) == 0 || entries[i].Model[0].Role != protocol.RoleUser {
			continue
		}
		if title := TitleFromPrompt(entries[i].Model[0].Text); title != "" {
			return title
		}
	}
	return ""
}

// lastActivity returns the newest entry timestamp, falling back to the
// session's creation time so a freshly created session still sorts.
func (s *Store) lastActivity(entries []EntryRecord) string {
	newest := s.createdAt
	newestAt, _ := parseTimestamp(newest)
	for _, record := range entries {
		var data messageData
		if len(record.Data) == 0 || json.Unmarshal(record.Data, &data) != nil || data.Timestamp == "" {
			continue
		}
		at, err := parseTimestamp(data.Timestamp)
		if err != nil {
			continue
		}
		if at.After(newestAt) {
			newest, newestAt = data.Timestamp, at
		}
	}
	return newest
}

func parseTimestamp(value string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, value)
}

// OpenStoreReadOnly opens a session directory directly without acquiring a lock.
func OpenStoreReadOnly(dir, sessionID string) (*Store, error) {
	storage, err := OpenJSONL(dir, JSONLOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	session := NewSession(storage, SessionOptions{})
	store := &Store{
		dir:            dir,
		path:           filepath.Join(dir, mainFileName),
		id:             sessionID,
		storage:        storage,
		session:        session,
		opts:           StoreOptions{ReadOnly: true},
		conversationID: RootConversationID,
	}
	meta, err := store.readMeta()
	if err != nil {
		_ = session.Close(context.Background())
		return nil, err
	}
	store.applyMeta(meta)
	return store, nil
}

func entryProjection(record *EntryRecord) Entry {
	var message *protocol.Message
	if len(record.Model) > 0 {
		copied := cloneMessages(record.Model[:1])[0]
		message = &copied
	}
	var data messageData
	if len(record.Data) > 0 {
		_ = json.Unmarshal(record.Data, &data)
	}
	var compaction *CompactionSummary
	if record.Kind == compactionKind {
		var details compactionData
		if len(record.Data) > 0 && json.Unmarshal(record.Data, &details) == nil {
			compaction = &CompactionSummary{
				Summary:      details.Summary,
				TokensBefore: details.TokensBefore,
				TokensAfter:  details.TokensAfter,
			}
		}
	}
	return Entry{
		ID:         strconv.FormatUint(uint64(record.ID), 10),
		Type:       EntryType(record.Kind),
		Timestamp:  data.Timestamp,
		Message:    message,
		Model:      data.Model,
		StopReason: data.StopReason,
		Error:      data.Error,
		Usage:      cloneUsagePointer(data.Usage),
		ThinkingMs: data.ThinkingMs,
		ToolMs:     data.ToolMs,
		TurnMs:     data.TurnMs,
		Compaction: compaction,
		Level:      data.Level,
		Text:       data.Text,
	}
}

func (s *Store) encodeNoticeData(level, text string) json.RawMessage {
	data := messageData{
		Timestamp: s.opts.clock().UTC().Format(time.RFC3339Nano),
		Level:     level,
		Text:      text,
	}
	encoded, _ := json.Marshal(data)
	return encoded
}

func (s *Store) encodeMessageData(meta *MessageMeta) json.RawMessage {
	return encodeMessageDataAt(meta, s.opts.clock())
}

func encodeMessageDataAt(meta *MessageMeta, now time.Time) json.RawMessage {
	data := messageData{
		Timestamp:  now.UTC().Format(time.RFC3339Nano),
		Model:      meta.Model,
		StopReason: meta.StopReason,
		Error:      meta.Error,
		Usage:      cloneUsagePointer(meta.Usage),
		ThinkingMs: meta.ThinkingMs,
		ToolMs:     meta.ToolMs,
		TurnMs:     meta.TurnMs,
	}
	encoded, _ := json.Marshal(data)
	return encoded
}

func cloneUsagePointer(usage *protocol.Usage) *protocol.Usage {
	if usage == nil {
		return nil
	}
	copied := *usage
	if usage.Cost != nil {
		cost := *usage.Cost
		copied.Cost = &cost
	}
	if usage.CacheWrite1h != nil {
		value := *usage.CacheWrite1h
		copied.CacheWrite1h = &value
	}
	if usage.Reasoning != nil {
		value := *usage.Reasoning
		copied.Reasoning = &value
	}
	return &copied
}

func normalizeMessage(message *protocol.Message) *protocol.Message {
	copied := *message
	if len(message.ToolCalls) > 0 {
		copied.ToolCalls = make([]protocol.ToolCall, len(message.ToolCalls))
		for i := range message.ToolCalls {
			call := message.ToolCalls[i]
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
	}
	return &copied
}

func validateTransportMessage(message *protocol.Message) error {
	switch message.Role {
	case protocol.RoleUser, protocol.RoleAssistant:
	case protocol.RoleTool:
		if message.ToolCallID == "" || message.ToolName == "" {
			return newError(msgToolEntryMissing, ErrCorrupt)
		}
	default:
		return newError(msgEntryRole, ErrCorrupt, message.Role)
	}
	for _, call := range message.ToolCalls {
		if call.ID == "" || call.Name == "" {
			return newError(msgToolCallMissing, ErrCorrupt)
		}
		if len(call.Arguments) > 0 && !json.Valid(call.Arguments) {
			return newError(msgInvalidToolArgs, ErrCorrupt)
		}
	}
	return nil
}

// legacyImport mirrors the old single-document jsonc format.
type legacyImport struct {
	Type          string `json:"type"`
	Version       int    `json:"version"`
	ID            string `json:"id"`
	Timestamp     string `json:"timestamp"`
	CWD           string `json:"cwd"`
	ParentSession string `json:"parentSession,omitempty"`
	Entries       []struct {
		ID         string              `json:"id"`
		Type       string              `json:"type"`
		Message    *protocol.Message   `json:"message"`
		Model      string              `json:"model"`
		StopReason protocol.StopReason `json:"stopReason"`
		Error      string              `json:"error"`
		Usage      *protocol.Usage     `json:"usage"`
	} `json:"entries"`
	Snapshots []struct {
		ID         string              `json:"id"`
		Type       string              `json:"type"`
		Message    *protocol.Message   `json:"message"`
		Model      string              `json:"model"`
		StopReason protocol.StopReason `json:"stopReason"`
		Error      string              `json:"error"`
		Usage      *protocol.Usage     `json:"usage"`
	} `json:"snapshots"`
}

func migrateLegacySession(root, legacyPath string, opts StoreOptions) (string, error) {
	data, err := os.ReadFile(legacyPath)
	if err != nil {
		return "", newError(msgReadLegacy, err)
	}
	standard, err := hujson.Standardize(data)
	if err != nil {
		return "", newError(msgCorruptCause, ErrCorrupt, err)
	}
	var document legacyImport
	if err := json.Unmarshal(standard, &document); err != nil {
		return "", newError(msgCorruptCause, ErrCorrupt, err)
	}
	if document.Type != "session" || document.Version != 1 || document.ID == "" {
		return "", newError(msgInvalidLegacy, ErrCorrupt)
	}
	slug, err := WorkspaceSlug(document.CWD)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, slug, sessionDirName(document.Timestamp, document.ID))
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", newError(msgCreateMigratedDir, err)
	}
	lock, err := acquireLock(filepath.Join(dir, lockFileName))
	if err != nil {
		return "", err
	}
	storage, err := OpenJSONL(dir, JSONLOptions{Fsync: opts.Fsync})
	if err != nil {
		lock.release()
		return "", err
	}
	session := NewSession(storage, SessionOptions{Now: opts.clock})
	allEntries := make([]struct {
		Message    *protocol.Message
		Model      string
		StopReason protocol.StopReason
		Error      string
		Usage      *protocol.Usage
	}, 0, len(document.Entries)+len(document.Snapshots))
	for _, entry := range document.Entries {
		allEntries = append(allEntries, struct {
			Message    *protocol.Message
			Model      string
			StopReason protocol.StopReason
			Error      string
			Usage      *protocol.Usage
		}{entry.Message, entry.Model, entry.StopReason, entry.Error, entry.Usage})
	}
	for _, entry := range document.Snapshots {
		if entry.Message == nil {
			break
		}
		if err := validateTransportMessage(entry.Message); err != nil {
			break
		}
		allEntries = append(allEntries, struct {
			Message    *protocol.Message
			Model      string
			StopReason protocol.StopReason
			Error      string
			Usage      *protocol.Usage
		}{entry.Message, entry.Model, entry.StopReason, entry.Error, entry.Usage})
	}
	err = session.Commit(context.Background(), func(tx *Tx) error {
		if _, err := tx.CreateRootConversation(); err != nil {
			return err
		}
		for _, entry := range allEntries {
			if entry.Message == nil {
				continue
			}
			message := *entry.Message
			if err := validateTransportMessage(&message); err != nil {
				return err
			}
			if _, err := tx.AppendEntry(RootConversationID, &EntryDraft{
				Kind:  "message",
				Model: []protocol.Message{message},
				Data: encodeMessageDataAt(&MessageMeta{
					Model:      entry.Model,
					StopReason: entry.StopReason,
					Error:      entry.Error,
					Usage:      entry.Usage,
				}, opts.clock()),
			}); err != nil {
				return err
			}
		}
		doc, err := tx.SessionDoc(sessionMetaDefinition, "", nil)
		if err != nil {
			return err
		}
		doc.Value["id"] = document.ID
		doc.Value["cwd"] = document.CWD
		doc.Value["createdAt"] = document.Timestamp
		if document.ParentSession != "" {
			doc.Value["parentSession"] = document.ParentSession
		}
		doc.Value["conversationId"] = float64(RootConversationID)
		return nil
	})
	if err != nil {
		_ = session.Close(context.Background())
		lock.release()
		return "", err
	}
	if err := session.Close(context.Background()); err != nil {
		lock.release()
		return "", err
	}
	lock.release()
	return dir, nil
}
