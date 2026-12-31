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
	at time.Time
	// depth is the walk depth the entries cover, counted like butil MaxDepth.
	depth   int
	entries []treeEntry
}

type cachedTree struct {
	snap atomic.Pointer[treeSnapshot]
}

var treeCache sync.Map // map[string]*cachedTree

// cachedTreeEntries returns the walked files and folders of dir covering at
// least depth, reusing a fresh walk that already reaches it and otherwise
// walking again. The slice is immutable after publishing, so readers share it.
func cachedTreeEntries(dir string, depth int, load func(int) []treeEntry) (entries []treeEntry, usedDepth int) {
	entry, _ := treeCache.LoadOrStore(dir, &cachedTree{})
	tree := entry.(*cachedTree)
	if snap := tree.snap.Load(); snap != nil && time.Since(snap.at) < cacheTTL && snap.depth >= depth {
		return snap.entries, snap.depth
	}
	entries = load(depth)
	usedDepth = depth
	tree.snap.Store(&treeSnapshot{at: time.Now(), depth: usedDepth, entries: entries})
	return entries, usedDepth
}

// resetTreeCache drops every cached walk; tests call it between trees.
func resetTreeCache() {
	treeCache.Range(func(key, _ any) bool {
		treeCache.Delete(key)
		return true
	})
}
