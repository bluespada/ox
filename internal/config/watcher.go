package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/fsnotify/fsnotify"
)

// Watcher reloads the layered settings.json and models.json files when any
// watched file changes. Invalid reloads are reported on Errors and never stop
// the watcher.
type Watcher struct {
	fs     eventSource
	paths  LayerPaths
	load   func(LayerPaths) (*Snapshot, error)
	events chan *Snapshot
	errs   chan error
	done   chan struct{}
	once   sync.Once
}

type eventSource interface {
	Add(string) error
	Close() error
	Events() <-chan fsnotify.Event
	Errors() <-chan error
}

type fsSource struct {
	fw *fsnotify.Watcher
}

func (s fsSource) Add(path string) error         { return s.fw.Add(path) }
func (s fsSource) Close() error                  { return s.fw.Close() }
func (s fsSource) Events() <-chan fsnotify.Event { return s.fw.Events }
func (s fsSource) Errors() <-chan error          { return s.fw.Errors }

func NewWatcher(paths LayerPaths) (*Watcher, error) {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("config: watch: %w", err)
	}
	w, err := newWatcher(paths, fsSource{fw: fw})
	if err != nil {
		_ = fw.Close()
		return nil, err
	}
	return w, nil
}

func newWatcher(paths LayerPaths, source eventSource) (*Watcher, error) {
	watched := make(map[string]bool)
	for _, path := range []string{paths.GlobalSettings, paths.ProjectSettings, paths.GlobalModels, paths.ProjectModels} {
		if path == "" {
			continue
		}
		dir := filepath.Clean(filepath.Dir(path))
		if watched[dir] {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("config: watch %s: %w", path, err)
		}
		if err := source.Add(dir); err != nil {
			return nil, fmt.Errorf("config: watch %s: %w", path, err)
		}
		watched[dir] = true
	}
	w := &Watcher{
		fs:     source,
		paths:  paths,
		load:   LoadLayers,
		events: make(chan *Snapshot, 1),
		errs:   make(chan error, 1),
		done:   make(chan struct{}),
	}
	go w.loop()
	return w, nil
}

// Events delivers the latest merged snapshot after each valid change. Older
// unread snapshots are dropped when the consumer is slower than the files.
func (w *Watcher) Events() <-chan *Snapshot { return w.events }

// Errors delivers reload failures such as invalid JSON or validation errors.
func (w *Watcher) Errors() <-chan error { return w.errs }

func (w *Watcher) Close() error {
	var err error
	w.once.Do(func() {
		close(w.done)
		err = w.fs.Close()
	})
	return err
}

func (w *Watcher) loop() {
	defer close(w.events)
	defer close(w.errs)
	for {
		select {
		case event, ok := <-w.fs.Events():
			if !ok {
				return
			}
			if !w.matches(event.Name) {
				continue
			}
			if event.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) == 0 {
				continue
			}
			w.reload()
		case err, ok := <-w.fs.Errors():
			if !ok {
				return
			}
			pushError(w.errs, err)
		case <-w.done:
			return
		}
	}
}

func (w *Watcher) matches(name string) bool {
	clean := filepath.Clean(name)
	for _, path := range []string{w.paths.GlobalSettings, w.paths.ProjectSettings, w.paths.GlobalModels, w.paths.ProjectModels} {
		if path != "" && clean == filepath.Clean(path) {
			return true
		}
	}
	return false
}

func (w *Watcher) reload() {
	snapshot, err := w.load(w.paths)
	if err != nil {
		pushError(w.errs, err)
		return
	}
	pushSnapshot(w.events, snapshot)
}

func pushSnapshot(ch chan *Snapshot, snapshot *Snapshot) {
	select {
	case ch <- snapshot:
		return
	default:
	}
	select {
	case <-ch:
	default:
	}
	select {
	case ch <- snapshot:
	default:
	}
}

func pushError(ch chan error, err error) {
	select {
	case ch <- err:
		return
	default:
	}
	select {
	case old := <-ch:
		_ = old
	default:
	}
	select {
	case ch <- err:
	default:
	}
}
