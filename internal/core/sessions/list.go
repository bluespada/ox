package sessions

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bluespada/ox/internal/protocol"
)

// maxListWorkers caps the goroutines List keeps busy; opening one session is
// IO bound, so more workers stop paying off quickly.
const maxListWorkers = 16

// fanout calls fn for every index in [0,n) on up to workers goroutines. Each
// index is owned by one goroutine, so fn writes slot i without locks; wg.Wait
// orders those writes before the caller reads them.
func fanout(n, workers int, fn func(i int)) {
	if n <= 1 {
		for i := range n {
			fn(i)
		}
		return
	}
	var wg sync.WaitGroup
	var next atomic.Int64
	workers = min(max(workers, 1), n)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}

// List returns session summaries under root ordered oldest first. Every
// workspace directory holds session files named <id>.jsonl; their locks are
// ignored. Sessions are read on a worker per CPU.
func List(root string) ([]Summary, error) {
	files := listSessionFiles(root)
	summaries := make([]Summary, 0, len(files))
	if len(files) == 0 {
		return summaries, nil
	}
	found := make([]Summary, len(files))
	ok := make([]bool, len(files))
	workers := min(max(runtime.GOMAXPROCS(0), 1), maxListWorkers)
	fanout(len(files), workers, func(i int) {
		found[i], ok[i] = readSummary(files[i])
	})
	for i := range files {
		if ok[i] {
			summaries = append(summaries, found[i])
		}
	}
	sort.Slice(summaries, func(i, j int) bool { return summaries[i].CreatedAt < summaries[j].CreatedAt })
	return summaries, nil
}

// listSessionFiles returns every session file under root: root/<slug>/<id>.jsonl.
func listSessionFiles(root string) []string {
	workspaces, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var files []string
	for _, workspace := range workspaces {
		if !workspace.IsDir() {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(root, workspace.Name()))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".jsonl") || strings.HasPrefix(name, ".") {
				continue
			}
			files = append(files, filepath.Join(root, workspace.Name(), name))
		}
	}
	return files
}

// readSummary opens one session file read-only and summarizes it. A missing
// or unreadable file yields no summary.
func readSummary(path string) (Summary, bool) {
	if _, err := os.Stat(path); err != nil {
		return Summary{}, false
	}
	store, err := OpenStoreReadOnly(path, sessionIDFromPath(path))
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
		Open:      isSessionOpen(sessionLockPathFor(path)),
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

// sessionIDFromPath returns the session ID encoded in a session file name.
func sessionIDFromPath(path string) string {
	return strings.TrimSuffix(filepath.Base(path), ".jsonl")
}
