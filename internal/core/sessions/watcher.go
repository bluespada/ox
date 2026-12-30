package sessions

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/fsnotify/fsnotify"
)

// Catalog caches the session summaries under one root and keeps the cache
// fresh with an fsnotify event loop. One goroutine owns the cache: it reads
// the tree, applies events, and publishes an immutable snapshot. Readers only
// load the snapshot pointer, so the cache takes no lock.
type Catalog struct {
	root string

	// snap is the last published snapshot. Readers load it; the loop is the
	// only writer.
	snap atomic.Pointer[[]Summary]

	// requests carries every read to the loop, which settles pending file
	// system changes before answering.
	requests chan *readRequest

	fw     *fsnotify.Watcher
	done   chan struct{}
	closed sync.Once
}

// readRequest is one Summaries call waiting on the loop.
type readRequest struct {
	result []Summary
	ready  chan struct{}
}

// OpenCatalog builds a catalog over root, loading every session once and
// watching the tree for changes.
func OpenCatalog(root string) (*Catalog, error) {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	c := &Catalog{
		root:     root,
		requests: make(chan *readRequest),
		fw:       fw,
		done:     make(chan struct{}),
	}
	c.watchTree()
	go c.loop()
	if _, err := c.Summaries(); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// Close stops the event loop and its watcher. Reads after Close return the
// last published snapshot.
func (c *Catalog) Close() {
	c.closed.Do(func() {
		close(c.done)
		_ = c.fw.Close()
	})
}

// Summaries returns every session under the root ordered oldest first.
func (c *Catalog) Summaries() ([]Summary, error) {
	req := &readRequest{ready: make(chan struct{})}
	select {
	case c.requests <- req:
	case <-c.done:
		return c.published(), nil
	}
	<-req.ready
	return req.result, nil
}

// Search returns the catalog's sessions matching q, newest first. The root of
// q is ignored: the catalog is bound to one root.
func (c *Catalog) Search(q SessionQuery) ([]Summary, error) {
	summaries, err := c.Summaries()
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(q.Query))
	out := make([]Summary, 0, len(summaries))
	for i := range summaries {
		summary := &summaries[i]
		if q.CWD != "" && summary.CWD != q.CWD {
			continue
		}
		if needle != "" && !matches(summary, needle) {
			continue
		}
		out = append(out, *summary)
	}
	sort.SliceStable(out, func(i, j int) bool { return newer(out[i].UpdatedAt, out[j].UpdatedAt) })
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

// published returns the last snapshot without asking the loop; nil before the
// first publish.
func (c *Catalog) published() []Summary {
	if snap := c.snap.Load(); snap != nil {
		return *snap
	}
	return nil
}

// loop owns the cache. It is the only goroutine that touches entries, dirty,
// and rescan, so they need no lock. It settles on every read and every event
// before answering, and publishes a new snapshot whenever it changes entries.
func (c *Catalog) loop() {
	var (
		entries map[string]Summary
		dirty   = map[string]bool{}
		rescan  bool
	)
	publish := func() {
		list := make([]Summary, 0, len(entries))
		for _, summary := range entries {
			list = append(list, summary)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt < list[j].CreatedAt })
		c.snap.Store(&list)
	}
	settle := func() {
		switch {
		case entries == nil || rescan:
			dirs := listDirs(c.root)
			fresh := readSummaries(dirs)
			entries = fresh
			dirty = map[string]bool{}
			for _, dir := range dirs {
				if _, ok := fresh[dir]; !ok {
					// A directory without main.jsonl yet stays dirty so a
					// read retries it once the file appears.
					dirty[dir] = true
				}
			}
			rescan = false
			c.watchTree()
		case len(dirty) > 0:
			dirs := make([]string, 0, len(dirty))
			for dir := range dirty {
				dirs = append(dirs, dir)
			}
			dirty = map[string]bool{}
			for dir, summary := range readSummaries(dirs) {
				entries[dir] = summary
			}
			for _, dir := range dirs {
				if _, ok := entries[dir]; !ok {
					delete(entries, dir)
				}
			}
		default:
			return
		}
		publish()
	}
	for {
		select {
		case <-c.done:
			c.drainRequests()
			return
		case event, ok := <-c.fw.Events:
			if !ok {
				c.drainRequests()
				return
			}
			if c.mark(event, dirty) {
				rescan = true
			}
			settle()
		case _, ok := <-c.fw.Errors:
			if !ok {
				c.drainRequests()
				return
			}
		case req := <-c.requests:
			settle()
			req.result = c.published()
			close(req.ready)
		}
	}
}

// drainRequests answers reads still waiting when the loop stops.
func (c *Catalog) drainRequests() {
	for {
		select {
		case req := <-c.requests:
			req.result = c.published()
			close(req.ready)
		default:
			return
		}
	}
}

// mark applies one fsnotify event to the dirty set and reports whether the
// tree itself changed and needs a full rescan.
func (c *Catalog) mark(event fsnotify.Event, dirty map[string]bool) bool {
	if event.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename|fsnotify.Remove) == 0 {
		return false
	}
	if event.Name == c.root {
		return true
	}
	rel, err := filepath.Rel(c.root, event.Name)
	if err != nil || strings.HasPrefix(rel, "..") {
		// An ancestor of the root changed while the root did not exist yet.
		return true
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	switch len(parts) {
	case 1:
		// A workspace directory appeared or went away.
		if event.Op&(fsnotify.Create|fsnotify.Rename) != 0 {
			_ = c.fw.Add(event.Name)
		}
		return true
	case 2:
		// A session directory appeared or went away.
		if isSessionDir(event.Name) && event.Op&(fsnotify.Create|fsnotify.Rename) != 0 {
			_ = c.fw.Add(event.Name)
		}
		return true
	case 3:
		// A write inside a session marks only that session.
		dirty[filepath.Join(c.root, parts[0], parts[1])] = true
	}
	return false
}

// watchTree adds watches on the root, every workspace directory, and every
// session directory so creations and writes anywhere under root are seen. When
// the root does not exist yet the nearest existing ancestor is watched; its
// event marks the cache stale and the next read re-arms the watch.
func (c *Catalog) watchTree() {
	if err := c.fw.Add(c.root); err != nil {
		if ancestor := nearestExistingDir(filepath.Dir(c.root)); ancestor != "" {
			_ = c.fw.Add(ancestor)
		}
		return
	}
	for _, ws := range childDirs(c.root) {
		_ = c.fw.Add(ws)
		for _, sessionDir := range childDirs(ws) {
			if isSessionDir(sessionDir) {
				_ = c.fw.Add(sessionDir)
			}
		}
	}
}

// nearestExistingDir returns dir or the first ancestor of it that exists.
func nearestExistingDir(dir string) string {
	for {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func isSessionDir(path string) bool {
	return strings.HasPrefix(filepath.Base(path), "session-")
}

// childDirs lists the directory children of dir, empty when dir is unreadable.
func childDirs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, filepath.Join(dir, entry.Name()))
		}
	}
	return dirs
}

// readSummaries reads each session directory's summary in parallel.
func readSummaries(dirs []string) map[string]Summary {
	out := make(map[string]Summary, len(dirs))
	if len(dirs) == 0 {
		return out
	}
	workers := min(max(runtime.GOMAXPROCS(0), 1), len(dirs), maxListWorkers)
	var mu sync.Mutex
	var wg sync.WaitGroup
	work := make(chan string)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for dir := range work {
				if summary, ok := readSummary(dir); ok {
					mu.Lock()
					out[dir] = summary
					mu.Unlock()
				}
			}
		}()
	}
	for _, dir := range dirs {
		work <- dir
	}
	close(work)
	wg.Wait()
	return out
}
