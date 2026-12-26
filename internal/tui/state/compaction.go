package state

import (
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
)

// ApplyCompaction buffers ev until every earlier event of its compaction
// cycle is applied, so the start, result or error, and end events land in the
// order the compaction produced them regardless of which bus handler goroutine
// got there first. A cycle number this reducer has not seen is adopted, so a
// screen created after earlier compactions still renders the next one.
func (r *Reducer) ApplyCompaction(ev payload.CompactionPayload) {
	r.store.Update(func(st *State) {
		c := &st.compactTracker
		if ev.Seq == 0 {
			// An unnumbered event carries no ordering claim; apply it as it comes.
			c.ready = append(c.ready, ev)
		} else {
			if !c.seen || ev.Cycle != c.cycle {
				// A cycle numbers its own events from 1, so an unseen cycle starts
				// at sequence 1 and a screen created after earlier compactions
				// still renders this one in order.
				c.seen = true
				c.cycle = ev.Cycle
				c.next = 1
				c.held = map[uint64]payload.CompactionPayload{}
			}
			switch {
			case ev.Seq < c.next:
				return
			case ev.Seq == c.next:
				c.next++
				c.ready = append(c.ready, ev)
				for {
					next, ok := c.held[c.next]
					if !ok {
						break
					}
					delete(c.held, c.next)
					c.next++
					c.ready = append(c.ready, next)
				}
			default:
				c.held[ev.Seq] = ev
			}
		}
		for i := range c.ready {
			applyCompaction(st, &c.ready[i])
		}
		c.ready = nil
	})
}

// applyCompaction folds one compaction event into st. It runs inside a store
// Update, so it reads and writes st directly.
func applyCompaction(st *State, ev *payload.CompactionPayload) {
	switch ev.Type {
	case events.EventSessionCompactStart:
		st.Status.Compacting = true
		st.Status.Activity = "Compacting context"
	case events.EventSessionCompactResult:
		// Live rendering matches pi: the kept rows stay under a notice that
		// the earlier history is gone, and the summary lands below them at its
		// chronological position. A resume renders the summary first, which
		// ActiveEntries already does.
		drop := min(max(ev.DropRows, 0), len(st.Entries))
		kept := st.Entries[drop:]
		next := make([]Entry, 0, len(kept)+2)
		if len(kept) > 0 {
			next = append(next, compactNoticeEntry(ev))
		}
		next = append(next, kept...)
		next = append(next, compactEntry(ev))
		for i := range next {
			st.bump(&next[i])
		}
		st.Entries = next
		st.Status.Compacting = false
		st.Status.Activity = ""
		st.Status.ContextUsed = ev.TokensAfter
	case events.EventSessionCompactErr:
		text := ev.Error
		if text == "" {
			text = "compaction failed"
		}
		st.Entries = append(st.Entries, Entry{Role: RoleSystem, Text: "compaction failed: " + text})
		st.bump(&st.Entries[len(st.Entries)-1])
		st.Status.Compacting = false
		st.Status.Activity = ""
	case events.EventSessionCompact:
		st.Status.Compacting = false
		st.Status.Activity = ""
	}
}

func compactNoticeEntry(ev *payload.CompactionPayload) Entry {
	return Entry{
		Role:         RoleCompactNotice,
		TokensBefore: ev.TokensBefore,
	}
}

func compactEntry(ev *payload.CompactionPayload) Entry {
	return Entry{
		Role:         RoleCompact,
		Text:         ev.Summary,
		TokensBefore: ev.TokensBefore,
		TokensAfter:  ev.TokensAfter,
	}
}
