package mention

import (
	"sync"
	"sync/atomic"
	"time"
)

// cacheTTL is how long a walked directory tree is reused across queries. The
// completion sends a query per rest window while typing, so one walk serves a
// burst and new files appear within a couple of seconds.
const cacheTTL = 2 * time.Second

type treeSnapshot struct {
	at    time.Time
	files []string
}

type cachedTree struct {
	snap atomic.Pointer[treeSnapshot]
}

var treeCache sync.Map // map[string]*cachedTree

// cachedFiles returns the walked files of dir, reusing the last walk while it
// is fresh. The slice is immutable after publishing, so readers share it.
func cachedFiles(dir string, load func() []string) []string {
	entry, _ := treeCache.LoadOrStore(dir, &cachedTree{})
	tree := entry.(*cachedTree)
	if snap := tree.snap.Load(); snap != nil && time.Since(snap.at) < cacheTTL {
		return snap.files
	}
	files := load()
	tree.snap.Store(&treeSnapshot{at: time.Now(), files: files})
	return files
}

// resetTreeCache drops every cached walk; tests call it between trees.
func resetTreeCache() {
	treeCache.Range(func(key, _ any) bool {
		treeCache.Delete(key)
		return true
	})
}
