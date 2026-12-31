package config

import (
	"os"
	"sync"
	"time"
)

// loadCache caches the last parsed snapshot per resolved layer set. Load
// stats the four layer files first; a hit returns the same *Snapshot without
// re-reading or re-merging. A changed mtime or a newly appearing file misses
// and reloads, so manual settings edits land on the next Load.
// Concurrency: mu guards the map. The snapshot pointer returned on a hit is
// shared; callers must not mutate it (they never did — LoadLayers built a
// fresh one each time, and nothing writes back into a Snapshot).
type loadCache struct {
	mu      sync.Mutex
	entries map[loadKey]loadEntry
}

type loadKey struct {
	globalSettings  string
	projectSettings string
	globalModels    string
	projectModels   string
}

type loadEntry struct {
	snapshot *Snapshot
	stamps   [4]fileStamp
}

type fileStamp struct {
	modTime time.Time
	size    int64
	exists  bool
}

var defaultLoadCache = &loadCache{entries: map[loadKey]loadEntry{}}

func layerPathsOf(paths LayerPaths) [4]string {
	return [4]string{paths.GlobalSettings, paths.ProjectSettings, paths.GlobalModels, paths.ProjectModels}
}

func stampFiles(paths [4]string) [4]fileStamp {
	var stamps [4]fileStamp
	for i, path := range paths {
		if path == "" {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		stamps[i] = fileStamp{modTime: info.ModTime(), size: info.Size(), exists: true}
	}
	return stamps
}

// loadLayersCached returns the snapshot for paths, reusing the cached one
// when every layer file's stamp is unchanged since it was parsed.
func loadLayersCached(paths LayerPaths) (*Snapshot, error) {
	key := loadKey{globalSettings: paths.GlobalSettings, projectSettings: paths.ProjectSettings, globalModels: paths.GlobalModels, projectModels: paths.ProjectModels}
	files := layerPathsOf(paths)
	stamps := stampFiles(files)

	defaultLoadCache.mu.Lock()
	if entry, ok := defaultLoadCache.entries[key]; ok && entry.stamps == stamps {
		snapshot := entry.snapshot
		defaultLoadCache.mu.Unlock()
		return snapshot, nil
	}
	defaultLoadCache.mu.Unlock()

	snapshot, err := LoadLayers(paths)
	if err != nil {
		return nil, err
	}
	// Re-stamp after the read so a file changed mid-load is not frozen as
	// current; the next Load then sees a different stamp and reloads.
	stamps = stampFiles(files)
	defaultLoadCache.mu.Lock()
	defaultLoadCache.entries[key] = loadEntry{snapshot: snapshot, stamps: stamps}
	defaultLoadCache.mu.Unlock()
	return snapshot, nil
}
