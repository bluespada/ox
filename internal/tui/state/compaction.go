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
	r.compactMu.Lock()
	if ev.Seq == 0 {
		// An unnumbered event carries no ordering claim; apply it as it comes.
		r.compactReady = append(r.compactReady, ev)
	} else {
		if !r.compactSeen || ev.Cycle != r.compactCycle {
			// A cycle numbers its own events from 1, so an unseen cycle starts
			// at sequence 1 and a screen created after earlier compactions
			// still renders this one in order.
			r.compactSeen = true
			r.compactCycle = ev.Cycle
			r.compactNext = 1
			r.compactHeld = map[uint64]payload.CompactionPayload{}
		}
		switch {
		case ev.Seq < r.compactNext:
			r.compactMu.Unlock()
			return
		case ev.Seq == r.compactNext:
			r.compactNext++
			r.compactReady = append(r.compactReady, ev)
			for {
				next, ok := r.compactHeld[r.compactNext]
				if !ok {
					break
				}
				delete(r.compactHeld, r.compactNext)
				r.compactNext++
				r.compactReady = append(r.compactReady, next)
			}
		default:
			r.compactHeld[ev.Seq] = ev
		}
	}
	if r.compactActive || len(r.compactReady) == 0 {
		r.compactMu.Unlock()
		return
	}
	r.compactActive = true
	run := r.compactReady
	r.compactReady = nil
	r.compactMu.Unlock()

	for {
		for len(run) > 0 {
			batch := run[:min(len(run), foldBatch)]
			run = run[len(batch):]
			r.store.Update(func(st *State) {
				for i := range batch {
					applyCompaction(st, &batch[i])
				}
			})
		}
		r.compactMu.Lock()
		if len(r.compactReady) == 0 {
			r.compactActive = false
			r.compactMu.Unlock()
			return
		}
		run = r.compactReady
		r.compactReady = nil
		r.compactMu.Unlock()
	}
}

// applyCompaction folds one compaction event into st. It runs inside a store
// Update, so it reads and writes st directly.
func applyCompaction(st *State, ev *payload.CompactionPayload) {
	switch ev.Type {
	case events.EventSessionCompactStart:
		st.Status.Compacting = true
		st.Status.Activity = "Compacting context"
	case events.EventSessionCompactResult:
		// The compaction superseded the leading rows it summarized. Drop
		// those and land the compact row at the leaf, where the compaction
		// ran, so the kept tail stays in order above it and the summary reads
		// at the point it was produced rather than off the top of the screen.
		drop := min(max(ev.DropRows, 0), len(st.Entries))
		kept := st.Entries[drop:]
		next := make([]Entry, 0, len(kept)+1)
		next = append(next, kept...)
		next = append(next, compactEntry(ev))
		for i := range next {
			bump(&next[i])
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
		bump(&st.Entries[len(st.Entries)-1])
		st.Status.Compacting = false
		st.Status.Activity = ""
	case events.EventSessionCompact:
		st.Status.Compacting = false
		st.Status.Activity = ""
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
