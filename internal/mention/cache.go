package mention

import (
	"sync"
	"sync/atomic"
	"time"
)

// cacheTTL is how long a walked directory tree is reused across queries. The
// completion sends a query per rest window while typing, so one walk serves a
// burst and new entries appear within a couple of seconds.
const cacheTTL = 2 * time.Second

type treeSnapshot struct {
	at      time.Time
	entries []treeEntry
}

type cachedTree struct {
	snap atomic.Pointer[treeSnapshot]
}

var treeCache sync.Map // map[string]*cachedTree

// cachedTreeEntries returns the walked files and folders of dir, reusing the
// last walk while it is fresh. The slice is immutable after publishing, so
// readers share it.
func cachedTreeEntries(dir string, load func() []treeEntry) []treeEntry {
	entry, _ := treeCache.LoadOrStore(dir, &cachedTree{})
	tree := entry.(*cachedTree)
	if snap := tree.snap.Load(); snap != nil && time.Since(snap.at) < cacheTTL {
		return snap.entries
	}
	entries := load()
	tree.snap.Store(&treeSnapshot{at: time.Now(), entries: entries})
	return entries
}

// resetTreeCache drops every cached walk; tests call it between trees.
func resetTreeCache() {
	treeCache.Range(func(key, _ any) bool {
		treeCache.Delete(key)
		return true
	})
}
