package complete

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// FileLister returns the @mention items for query under root: the entries of
// the directory the query names, keeping those that start with its last
// segment. Directories end in a slash so accepting them keeps completing.
func FileLister(root string) func(query string) []Completion {
	return func(query string) []Completion {
		if root == "" {
			return nil
		}
		dir, base := filepath.Split(query)
		dir = strings.TrimPrefix(dir, "/")
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			return nil
		}
		out := make([]Completion, 0, len(entries))
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
				continue
			}
			if !strings.HasPrefix(name, base) {
				continue
			}
			value := dir + name
			if entry.IsDir() {
				value += "/"
			}
			out = append(out, Completion{Value: value, Label: "@" + value, Category: "File"})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Value < out[j].Value })
		return out
	}
}
