package sessions

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"
)

// Catalog caches the session summaries under one root and keeps the cache
// fresh with an fsnotify watcher: a new session directory or a write inside a
// session marks only that directory dirty, and the next Summaries or Search
// re-reads just those directories instead of the whole root.
type Catalog struct {
	root string

	mu      sync.Mutex
	entries map[string]Summary
	dirty   map[string]bool
	// rescan reports that the tree itself changed (a workspace or session
	// directory appeared or went away) and the dirty set alone is not enough.
	rescan bool
	loaded bool

	fw     *fsnotify.Watcher
	done   chan struct{}
	closed sync.Once
}

// OpenCatalog builds a catalog over root, loading every session once and
// watching the tree for changes.
func OpenCatalog(root string) (*Catalog, error) {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	c := &Catalog{
		root:    root,
		entries: map[string]Summary{},
		dirty:   map[string]bool{},
		fw:      fw,
		done:    make(chan struct{}),
	}
	if _, err := c.SummariesErr(); err != nil {
		_ = fw.Close()
		return nil, err
	}
	c.watchTree()
	go c.loop()
	return c, nil
}

// Close stops the watcher. Summaries after Close returns whatever was cached.
func (c *Catalog) Close() {
	c.closed.Do(func() {
		close(c.done)
		_ = c.fw.Close()
	})
}

// Summaries returns every session under the root ordered oldest first.
func (c *Catalog) Summaries() []Summary {
	list, _ := c.SummariesErr()
	return list
}

// SummariesErr is Summaries with the refresh error returned.
func (c *Catalog) SummariesErr() ([]Summary, error) {
	c.mu.Lock()
	if !c.loaded || c.rescan {
		c.mu.Unlock()
		if err := c.reload(); err != nil {
			return nil, err
		}
	} else {
		var refresh []string
		for dir := range c.dirty {
			refresh = append(refresh, dir)
		}
		c.dirty = map[string]bool{}
		c.mu.Unlock()
		c.refresh(refresh)
	}
	c.mu.Lock()
	list := make([]Summary, 0, len(c.entries))
	for _, summary := range c.entries {
		list = append(list, summary)
	}
	c.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt < list[j].CreatedAt })
	return list, nil
}

// reload reads every session directory under the root. A directory that has
// no main.jsonl yet (or failed to read) stays dirty so the next read retries
// it: the file may appear between the walk and the watch being added.
func (c *Catalog) reload() error {
	dirs := listDirs(c.root)
	summaries := readSummaries(dirs)
	c.mu.Lock()
	c.entries = make(map[string]Summary, len(summaries))
	for dir, summary := range summaries {
		c.entries[dir] = summary
	}
	c.dirty = map[string]bool{}
	for _, dir := range dirs {
		if _, ok := summaries[dir]; !ok {
			c.dirty[dir] = true
		}
	}
	c.rescan = false
	c.loaded = true
	c.mu.Unlock()
	c.watchTree()
	return nil
}

// refresh re-reads only the dirty directories, dropping any that vanished.
func (c *Catalog) refresh(dirs []string) {
	if len(dirs) == 0 {
		return
	}
	summaries := readSummaries(dirs)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, dir := range dirs {
		if summary, ok := summaries[dir]; ok {
			c.entries[dir] = summary
		} else {
			delete(c.entries, dir)
		}
	}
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

func (c *Catalog) loop() {
	for {
		select {
		case <-c.done:
			return
		case event, ok := <-c.fw.Events:
			if !ok {
				return
			}
			c.handle(event)
		case _, ok := <-c.fw.Errors:
			if !ok {
				return
			}
		}
	}
}

// handle maps one fsnotify event onto the cache: a write inside a session
// marks that session dirty; a directory created or removed rescans the tree
// and refreshes the new session directories.
func (c *Catalog) handle(event fsnotify.Event) {
	if event.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename|fsnotify.Remove) == 0 {
		return
	}
	if event.Name == c.root {
		c.markRescan()
		return
	}
	rel, err := filepath.Rel(c.root, event.Name)
	if err != nil || strings.HasPrefix(rel, "..") {
		// An ancestor of the root changed (the root did not exist when the
		// watcher started); the next read rescans and re-arms the watch.
		c.markRescan()
		return
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	switch len(parts) {
	case 1:
		// A workspace directory was created or removed.
		c.markRescan()
		if event.Op&(fsnotify.Create|fsnotify.Rename) != 0 {
			_ = c.fw.Add(event.Name)
		}
	case 2:
		// A session directory appeared or went away.
		if isSessionDir(event.Name) && event.Op&(fsnotify.Create|fsnotify.Rename) != 0 {
			_ = c.fw.Add(event.Name)
		}
		c.markRescan()
	case 3:
		c.mu.Lock()
		c.dirty[filepath.Join(c.root, parts[0], parts[1])] = true
		c.mu.Unlock()
	}
}

func (c *Catalog) markRescan() {
	c.mu.Lock()
	c.rescan = true
	c.mu.Unlock()
}

// Search returns the catalog's sessions matching q, newest first. The root of
// q is ignored: the catalog is bound to one root.
func (c *Catalog) Search(q SessionQuery) ([]Summary, error) {
	summaries := c.Summaries()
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
