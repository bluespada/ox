package sessions

import (
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/bluespada/butil"

	"github.com/bluespada/ox/internal/protocol"
)

// maxListWorkers caps the goroutines List keeps busy; opening one session is
// IO bound, so more workers stop paying off quickly.
const maxListWorkers = 16

// List returns session summaries under root ordered oldest first. The tree is
// walked with butil and the session stores are read on a worker per CPU.
func List(root string) ([]Summary, error) {
	dirs := listDirs(root)
	summaries := make([]Summary, 0, len(dirs))
	if len(dirs) == 0 {
		return summaries, nil
	}
	workers := min(max(runtime.GOMAXPROCS(0), 1), len(dirs), maxListWorkers)
	var mu sync.Mutex
	var wg sync.WaitGroup
	dirsCh := make(chan string)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for dir := range dirsCh {
				if summary, ok := readSummary(dir); ok {
					mu.Lock()
					summaries = append(summaries, summary)
					mu.Unlock()
				}
			}
		}()
	}
	for _, dir := range dirs {
		dirsCh <- dir
	}
	close(dirsCh)
	wg.Wait()
	sort.Slice(summaries, func(i, j int) bool { return summaries[i].CreatedAt < summaries[j].CreatedAt })
	return summaries, nil
}

// listDirs returns every session directory under root: a workspace directory
// holding a session directory holding main.jsonl.
func listDirs(root string) []string {
	var dirs []string
	var mu sync.Mutex
	// Depth 3 counts the root as depth 1: root/workspace/session/main.jsonl.
	_ = butil.Walk([]string{root}, butil.WalkOptions{MaxDepth: 3, Hidden: true}, func(entry butil.WalkEntry) {
		if entry.IsDir || filepath.Base(entry.Path) != mainFileName {
			return
		}
		mu.Lock()
		dirs = append(dirs, filepath.Dir(entry.Path))
		mu.Unlock()
	})
	return dirs
}

// readSummary opens one session read-only and summarizes it, using the same
// rules as List always has.
func readSummary(dir string) (Summary, bool) {
	base := filepath.Base(dir)
	underscore := strings.LastIndexByte(base, '_')
	if underscore < 0 {
		return Summary{}, false
	}
	store, err := OpenStoreReadOnly(dir, base[underscore+1:])
	if err != nil {
		return Summary{}, false
	}
	defer func() { _ = store.Close() }()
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
	return summary, true
}
