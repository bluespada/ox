package sessions

import (
	"encoding/json"
	"strconv"

	"github.com/bluespada/ox/internal/protocol"
)

// UsageTotals is a session's persisted spend and the active context size.
//
// Every field except ContextUsed is cumulative and stored in the session meta
// doc, so compaction can prune entries without losing spend: the meta doc is
// updated in the same commit as the entries it counts. ContextUsed is derived
// from the newest response after the last compaction, so it shrinks when a
// compaction supersedes the context that produced it. A session that predates
// these meta keys reports zero spend.
type UsageTotals struct {
	Session     protocol.Usage
	ContextUsed int
	Turns       int
}

// recordUsageMeta folds one committed message's usage and turn count into the
// session meta doc inside the committing transaction, so the totals commit
// atomically with the entry and survive compaction pruning it later.
func (s *Store) recordUsageMeta(tx *Tx, message *protocol.Message, meta *MessageMeta) error {
	if s.opts.ReadOnly || message == nil {
		return nil
	}
	doc, err := tx.SessionDoc(sessionMetaDefinition, "", nil)
	if err != nil {
		return err
	}
	if doc.Value == nil {
		doc.Value = JSONObject{}
	}
	entry := &Entry{Type: KindMessage, Message: message}
	if meta != nil {
		entry.Usage = meta.Usage
	}
	appendUsageToMeta(doc.Value, entry)
	return nil
}

// appendUsageToMeta folds one committed entry's usage and turn count into the
// meta doc value. Entries without usage contribute nothing except a user
// message's turn count.
func appendUsageToMeta(doc JSONObject, entry *Entry) {
	if doc == nil || entry == nil {
		return
	}
	if entry.Usage != nil {
		foldUsage(doc, entry.Usage)
	}
	if entry.Type == KindMessage && entry.Message != nil && entry.Message.Role == protocol.RoleUser {
		doc["turns"] = json.Number(strconv.Itoa(intFromMeta(doc, "turns") + 1))
		// The first prompt that has text names the session until a title
		// generator replaces it. A stored title, even an empty one, is never
		// overwritten here.
		if _, ok := doc["title"]; !ok {
			if title := TitleFromPrompt(entry.Message.Text); title != "" {
				doc["title"] = title
			}
		}
	}
}

func foldUsage(doc JSONObject, usage *protocol.Usage) {
	doc["usageInput"] = json.Number(strconv.Itoa(intFromMeta(doc, "usageInput") + usage.Input))
	doc["usageOutput"] = json.Number(strconv.Itoa(intFromMeta(doc, "usageOutput") + usage.Output))
	doc["usageCacheRead"] = json.Number(strconv.Itoa(intFromMeta(doc, "usageCacheRead") + usage.CacheRead))
	doc["usageCacheWrite"] = json.Number(strconv.Itoa(intFromMeta(doc, "usageCacheWrite") + usage.CacheWrite))
	doc["usageTotalTokens"] = json.Number(strconv.Itoa(intFromMeta(doc, "usageTotalTokens") + usage.TotalTokens))
	if usage.Cost == nil {
		return
	}
	doc["usageCostKnown"] = true
	doc["usageCostInput"] = floatFromMeta(doc, "usageCostInput") + usage.Cost.Input
	doc["usageCostOutput"] = floatFromMeta(doc, "usageCostOutput") + usage.Cost.Output
	doc["usageCostCacheRead"] = floatFromMeta(doc, "usageCostCacheRead") + usage.Cost.CacheRead
	doc["usageCostCacheWrite"] = floatFromMeta(doc, "usageCostCacheWrite") + usage.Cost.CacheWrite
	doc["usageCostTotal"] = floatFromMeta(doc, "usageCostTotal") + usage.Cost.Total
}

// applyUsageMeta writes totals into a meta doc value, replacing whatever the
// doc had. Fork uses it to seed a new session from the entries it copied.
func applyUsageMeta(doc JSONObject, totals UsageTotals) {
	if doc == nil {
		return
	}
	doc["usageInput"] = json.Number(strconv.Itoa(totals.Session.Input))
	doc["usageOutput"] = json.Number(strconv.Itoa(totals.Session.Output))
	doc["usageCacheRead"] = json.Number(strconv.Itoa(totals.Session.CacheRead))
	doc["usageCacheWrite"] = json.Number(strconv.Itoa(totals.Session.CacheWrite))
	doc["usageTotalTokens"] = json.Number(strconv.Itoa(totals.Session.TotalTokens))
	doc["turns"] = json.Number(strconv.Itoa(totals.Turns))
	if cost := totals.Session.Cost; cost != nil {
		doc["usageCostKnown"] = true
		doc["usageCostInput"] = cost.Input
		doc["usageCostOutput"] = cost.Output
		doc["usageCostCacheRead"] = cost.CacheRead
		doc["usageCostCacheWrite"] = cost.CacheWrite
		doc["usageCostTotal"] = cost.Total
	}
}

// forkTotals computes the totals a fork inherits from the records it copies.
// The fork owns only those entries, so it must not inherit the source
// session's spend past the fork point.
func forkTotals(records []EntryRecord) UsageTotals {
	var totals UsageTotals
	for i := range records {
		entry := entryProjection(&records[i])
		if entry.Usage != nil {
			totals.Session = protocol.AddUsage(totals.Session, *entry.Usage)
		}
		if entry.Type == KindMessage && entry.Message != nil && entry.Message.Role == protocol.RoleUser {
			totals.Turns++
		}
	}
	return totals
}

// UsageTotals reads the session's cumulative usage from the meta doc plus the
// active context size from the entries after the last compaction marker. Staged
// rows of a running turn count toward Session and Turns.
func (s *Store) UsageTotals() UsageTotals {
	var totals UsageTotals
	meta, _ := s.readMeta()
	totals.Session = protocol.Usage{
		Input:       intFromMeta(meta, "usageInput"),
		Output:      intFromMeta(meta, "usageOutput"),
		CacheRead:   intFromMeta(meta, "usageCacheRead"),
		CacheWrite:  intFromMeta(meta, "usageCacheWrite"),
		TotalTokens: intFromMeta(meta, "usageTotalTokens"),
	}
	if known, _ := meta["usageCostKnown"].(bool); known {
		totals.Session.Cost = &protocol.Cost{
			Input:      floatFromMeta(meta, "usageCostInput"),
			Output:     floatFromMeta(meta, "usageCostOutput"),
			CacheRead:  floatFromMeta(meta, "usageCostCacheRead"),
			CacheWrite: floatFromMeta(meta, "usageCostCacheWrite"),
			Total:      floatFromMeta(meta, "usageCostTotal"),
		}
	}
	totals.Turns = intFromMeta(meta, "turns")
	s.pendingMu.Lock()
	for i := range s.pending {
		if s.pending[i].notice != nil {
			continue
		}
		if usage := s.pending[i].meta.Usage; usage != nil {
			totals.Session = protocol.AddUsage(totals.Session, *usage)
		}
		if s.pending[i].message.Role == protocol.RoleUser {
			totals.Turns++
		}
	}
	s.pendingMu.Unlock()
	for _, entry := range s.ActiveLiveEntries() {
		if entry.Type != KindMessage || entry.Usage == nil {
			continue
		}
		totals.ContextUsed = protocol.SessionContextTokens(*entry.Usage)
	}
	return totals
}

func intFromMeta(meta JSONObject, key string) int {
	switch value := meta[key].(type) {
	case json.Number:
		parsed, err := value.Int64()
		if err == nil {
			return int(parsed)
		}
	case float64:
		return int(value)
	case int:
		return value
	}
	return 0
}

func floatFromMeta(meta JSONObject, key string) float64 {
	switch value := meta[key].(type) {
	case float64:
		return value
	case json.Number:
		parsed, err := value.Float64()
		if err == nil {
			return parsed
		}
	}
	return 0
}
