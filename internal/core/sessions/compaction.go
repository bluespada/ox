package sessions

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/bluespada/ox/internal/protocol"
)

const (
	// compactionKind is the entry kind a compaction is persisted as.
	compactionKind = "compaction"
	// compactionToolResultChars bounds one serialized tool result.
	compactionToolResultChars = 2000
)

// CompactionResult is the outcome of one compaction.
type CompactionResult struct {
	Summary      string
	TokensBefore int
	TokensAfter  int
	// KeptMessages is how many model messages the compaction left in context.
	KeptMessages int
	// DroppedRows is how many leading transcript rows the compaction
	// superseded, so a screen drops exactly those and keeps everything else,
	// including rows the user added while the compaction ran.
	DroppedRows   int
	ReadFiles     []string
	ModifiedFiles []string
	Usage         *protocol.Usage
}

type compactionData struct {
	Summary       string   `json:"summary"`
	TokensBefore  int      `json:"tokensBefore"`
	TokensAfter   int      `json:"tokensAfter"`
	ReadFiles     []string `json:"readFiles,omitempty"`
	ModifiedFiles []string `json:"modifiedFiles,omitempty"`
}

// Summarizer performs the single completion compaction needs. The caller owns
// the provider; sessions owns what to ask and how to persist the answer.
type Summarizer interface {
	Summarize(ctx context.Context, system, prompt string) (string, *protocol.Usage, error)
}

// CompactionPreparation is the cut a compaction will summarize.
type CompactionPreparation struct {
	Messages        []protocol.Message
	TurnPrefix      []protocol.Message
	PreviousSummary string
	FirstKeptEntry  EntryID
	IsSplitTurn     bool
}

// PrepareCompaction returns the cut for compacting the active context while
// keeping roughly keepRecentTokens of the newest messages. It returns
// ErrNothingToCompact when there is nothing left to summarize.
func (s *Store) PrepareCompaction(keepRecentTokens int) (CompactionPreparation, error) {
	entries, err := s.activeEntries()
	if err != nil {
		return CompactionPreparation{}, err
	}
	prep, ok := prepareCompaction(entries, keepRecentTokens)
	if !ok {
		return CompactionPreparation{}, ErrNothingToCompact
	}
	return prep, nil
}

// Compact runs one summarization over the active context and persists the
// compaction entry. Nothing is written when the summarizer fails or ctx ends.
func (s *Store) Compact(ctx context.Context, keepRecentTokens int, summarizer Summarizer) (CompactionResult, error) {
	return s.CompactWith(ctx, keepRecentTokens, "", summarizer)
}

// CompactWith runs one compaction with optional extra focus instructions
// appended to the summary prompt, so /compact <prompt> steers what the
// summarizer emphasizes.
func (s *Store) CompactWith(ctx context.Context, keepRecentTokens int, instructions string, summarizer Summarizer) (CompactionResult, error) {
	entries, err := s.activeEntries()
	if err != nil {
		return CompactionResult{}, err
	}
	prep, ok := prepareCompaction(entries, keepRecentTokens)
	if !ok {
		return CompactionResult{}, ErrNothingToCompact
	}
	tokensBefore := estimateEntries(entries)
	system, prompt := SummarizePromptWith(&prep, instructions)
	text, usage, err := summarizer.Summarize(ctx, system, prompt)
	if err != nil {
		return CompactionResult{}, err
	}
	if prep.IsSplitTurn && len(prep.TurnPrefix) > 0 {
		prefix := prep
		prefix.Messages = prep.TurnPrefix
		prefix.TurnPrefix = nil
		prefix.IsSplitTurn = false
		prefixPrompt := turnPrefixPromptFor(prefix.Messages, instructions)
		prefixText, prefixUsage, prefixErr := summarizer.Summarize(ctx, summarizationSystemPrompt, prefixPrompt)
		if prefixErr != nil {
			return CompactionResult{}, prefixErr
		}
		usage = combineUsage(usage, prefixUsage)
		text = text + "\n\n---\n\n**Turn Context (split turn):**\n\n" + prefixText
	}
	if err := ctx.Err(); err != nil {
		return CompactionResult{}, err
	}
	readFiles, modifiedFiles := extractFileOps(prep.Messages, prep.TurnPrefix)
	summary := text + formatFileOperations(readFiles, modifiedFiles)
	kept := keptMessages(entries, prep.FirstKeptEntry)
	dropped := droppedRowCount(entries, prep.FirstKeptEntry)
	tokensAfter := estimateSummary(summary) + estimateMessages(kept)
	data, err := json.Marshal(compactionData{
		Summary:       summary,
		TokensBefore:  tokensBefore,
		TokensAfter:   tokensAfter,
		ReadFiles:     readFiles,
		ModifiedFiles: modifiedFiles,
	})
	if err != nil {
		return CompactionResult{}, err
	}
	marker, err := s.appendCompaction(summary, data, prep.FirstKeptEntry)
	if err != nil {
		return CompactionResult{}, err
	}
	if pruner, ok := s.storage.(interface{ PruneCompacted(EntryID) error }); ok {
		if err := pruner.PruneCompacted(marker); err != nil {
			return CompactionResult{}, err
		}
	}
	return CompactionResult{
		Summary:       summary,
		TokensBefore:  tokensBefore,
		TokensAfter:   tokensAfter,
		KeptMessages:  len(kept),
		DroppedRows:   dropped,
		ReadFiles:     readFiles,
		ModifiedFiles: modifiedFiles,
		Usage:         usage,
	}, nil
}

func (s *Store) appendCompaction(summary string, data json.RawMessage, firstKept EntryID) (EntryID, error) {
	head := firstKept
	var marker EntryID
	err := s.session.Commit(context.Background(), func(tx *Tx) error {
		entry, err := tx.AppendEntry(s.conversationID, &EntryDraft{
			Kind:  compactionKind,
			Head:  &head,
			Model: []protocol.Message{{Role: protocol.RoleUser, Text: compactionSummaryPrefix + summary + compactionSummarySuffix}},
			Data:  data,
		})
		if err == nil {
			marker = entry.ID
		}
		return err
	})
	return marker, err
}

// activeEntries returns the active context's entries in order: the latest head
// marker first, then every later entry with no head of its own.
func (s *Store) activeEntries() ([]EntryRecord, error) {
	marker, err := s.storage.FindLatestHeadMarker(context.Background(), s.conversationID, nil)
	if err != nil {
		return nil, err
	}
	if marker == nil {
		return s.visibleEntries()
	}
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
	return active, nil
}

// ActiveEntries returns the entries the model's context is built from, in
// order: the newest compaction marker first, then every later entry. A
// resumed screen replays these so a compaction renders as its compact row and
// the superseded history stays off screen.
func (s *Store) ActiveEntries() []Entry {
	records, err := s.activeEntries()
	if err != nil {
		return nil
	}
	entries := make([]Entry, 0, len(records))
	for _, record := range records {
		entries = append(entries, entryProjection(&record))
	}
	return entries
}

// keptMessages returns the model messages from firstKept on, the tail a
// compaction leaves in context.
func keptMessages(entries []EntryRecord, firstKept EntryID) []protocol.Message {
	for i, entry := range entries {
		if entry.ID == firstKept {
			return messagesOf(entries[i:])
		}
	}
	return nil
}

// droppedRowCount counts the transcript rows before firstKept that a
// compaction supersedes. A screen drops that many leading rows, so anything
// appended while the compaction ran stays on screen.
func droppedRowCount(entries []EntryRecord, firstKept EntryID) int {
	count := 0
	for i := range entries {
		if entries[i].ID == firstKept {
			return count
		}
		if entries[i].Head == nil && len(entries[i].Model) > 0 && isReplayedMessage(&entries[i].Model[0]) {
			count++
		}
	}
	return 0
}

// isReplayedMessage reports whether a persisted message becomes a transcript
// row on resume: a user prompt, a non-empty answer, or a tool result.
func isReplayedMessage(message *protocol.Message) bool {
	switch message.Role {
	case protocol.RoleUser, protocol.RoleTool:
		return true
	case protocol.RoleAssistant:
		return message.Text != ""
	}
	return false
}

// messagesOf flattens entries to their model messages, skipping the head
// markers that only anchor a compaction's start.
func messagesOf(entries []EntryRecord) []protocol.Message {
	var out []protocol.Message
	for _, entry := range entries {
		if entry.Head != nil {
			continue
		}
		out = append(out, entry.Model...)
	}
	return out
}

func prepareCompaction(entries []EntryRecord, keepRecentTokens int) (CompactionPreparation, bool) {
	if len(entries) == 0 {
		return CompactionPreparation{}, false
	}
	start := 0
	previous := ""
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Kind == compactionKind && entries[i].Head != nil {
			start = i + 1
			previous = compactionSummaryOf(&entries[i])
			break
		}
	}
	cut, ok := findCutPoint(entries, start, keepRecentTokens)
	if !ok {
		return CompactionPreparation{}, false
	}
	historyEnd := cut.firstKeptIndex
	if cut.isSplitTurn {
		historyEnd = cut.turnStartIndex
	}
	messages := messagesOf(entries[start:historyEnd])
	var prefix []protocol.Message
	if cut.isSplitTurn {
		prefix = messagesOf(entries[cut.turnStartIndex:cut.firstKeptIndex])
	}
	if len(messages) == 0 && len(prefix) == 0 {
		return CompactionPreparation{}, false
	}
	return CompactionPreparation{
		Messages:        messages,
		TurnPrefix:      prefix,
		PreviousSummary: previous,
		FirstKeptEntry:  entries[cut.firstKeptIndex].ID,
		IsSplitTurn:     cut.isSplitTurn,
	}, true
}

func compactionSummaryOf(entry *EntryRecord) string {
	var data compactionData
	if json.Unmarshal(entry.Data, &data) == nil && data.Summary != "" {
		return data.Summary
	}
	if len(entry.Model) > 0 {
		text := strings.TrimSuffix(strings.TrimPrefix(entry.Model[0].Text, compactionSummaryPrefix), compactionSummarySuffix)
		return text
	}
	return ""
}

type cutPoint struct {
	firstKeptIndex int
	turnStartIndex int
	isSplitTurn    bool
}

// findCutPoint walks backwards from the newest entry, accumulating estimated
// tokens until keepRecentTokens is reached, then cuts at the nearest valid cut
// point no earlier than that entry.
func findCutPoint(entries []EntryRecord, start, keepRecentTokens int) (cutPoint, bool) {
	cuts := validCutPoints(entries, start, len(entries))
	if len(cuts) == 0 {
		return cutPoint{}, false
	}
	if keepRecentTokens <= 0 {
		keepRecentTokens = 1
	}
	accumulated := 0
	cutIndex := cuts[0]
	found := false
	for i := len(entries) - 1; i >= start; i-- {
		tokens := estimateEntry(&entries[i])
		if tokens == 0 {
			continue
		}
		accumulated += tokens
		if accumulated >= keepRecentTokens {
			cutIndex = firstCutAtOrAfter(cuts, i)
			found = true
			break
		}
	}
	if !found {
		cutIndex = cuts[0]
	}
	startsTurn := isTurnStartEntry(&entries[cutIndex])
	turnStart := -1
	if !startsTurn {
		turnStart = findTurnStartEntry(entries, cutIndex, start)
	}
	return cutPoint{
		firstKeptIndex: cutIndex,
		turnStartIndex: turnStart,
		isSplitTurn:    !startsTurn && turnStart != -1,
	}, true
}

func validCutPoints(entries []EntryRecord, start, end int) []int {
	var cuts []int
	for i := start; i < end; i++ {
		if entries[i].Kind == compactionKind {
			continue
		}
		if hasCutPointMessage(&entries[i]) {
			cuts = append(cuts, i)
		}
	}
	return cuts
}

func hasCutPointMessage(entry *EntryRecord) bool {
	for i := range entry.Model {
		if entry.Model[i].Role != protocol.RoleTool {
			return true
		}
	}
	return false
}

func isTurnStartEntry(entry *EntryRecord) bool {
	if entry.Kind == compactionKind {
		return false
	}
	for i := range entry.Model {
		if entry.Model[i].Role == protocol.RoleUser {
			return true
		}
	}
	return false
}

func findTurnStartEntry(entries []EntryRecord, index, start int) int {
	for i := index; i >= start; i-- {
		if isTurnStartEntry(&entries[i]) {
			return i
		}
	}
	return -1
}

func firstCutAtOrAfter(cuts []int, index int) int {
	for _, candidate := range cuts {
		if candidate >= index {
			return candidate
		}
	}
	return cuts[len(cuts)-1]
}

// estimateChars is pi's chars/4 heuristic, rounded up: conservative and cheap.
func estimateChars(chars int) int { return (chars + 3) / 4 }

func estimateSummary(summary string) int { return estimateChars(len(summary)) }

func estimateEntry(entry *EntryRecord) int {
	if entry.Kind == compactionKind {
		return 0
	}
	return estimateMessages(entry.Model)
}

func estimateEntries(entries []EntryRecord) int {
	total := 0
	for i := range entries {
		total += estimateEntry(&entries[i])
	}
	return total
}

func estimateMessages(messages []protocol.Message) int {
	total := 0
	for i := range messages {
		total += estimateMessage(&messages[i])
	}
	return total
}

func estimateMessage(message *protocol.Message) int {
	chars := len(message.Text) + len(message.Reasoning)
	for _, call := range message.ToolCalls {
		chars += len(call.Name) + len(call.Arguments)
	}
	if message.Role == protocol.RoleTool && chars > compactionToolResultChars {
		chars = compactionToolResultChars
	}
	return estimateChars(chars)
}
