// Package find provides the find tool: fuzzy or glob file-name search with
// results grouped by directory so shared path prefixes are printed once.
package find

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/bluespada/butil"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

const Name = "find"

type arguments struct {
	Query string `json:"query"`
	Path  string `json:"path"`
	Ext   string `json:"ext"`
	Mode  string `json:"mode"`
	Limit int    `json:"limit"`
}

type Function struct{ cwd string }

func New(cwd string) []tools.Function { return []tools.Function{&Function{cwd: cwd}} }

func (t *Function) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        Name,
		Description: "Find files by name. Use this tool. Do not use shell fd for file names. Output is grouped by directory and capped at limit. A raw fd dump costs more tokens. mode=fuzzy (default) matches query bytes in order. Best matches first. mode=glob matches a pattern against the file name. mode=fixed matches a substring. path defaults to cwd. limit defaults to 50. If output is truncated, narrow query or path first. Raise limit only if the total is still too small to use.",
		Parameters: []protocol.Property{
			protocol.Required("query", "Fuzzy subsequence, glob pattern, or fixed substring.", protocol.String()),
			protocol.Optional("path", "Directory to search (default cwd).", protocol.String()),
			protocol.Optional("ext", "Comma-separated extension filter without dots, e.g. go,md.", protocol.String()),
			protocol.Optional("mode", "fuzzy, glob, or fixed. Default fuzzy.", protocol.String()),
			protocol.Optional("limit", "Max files returned (default 50).", protocol.Integer()),
		},
		Returns:      protocol.String(),
		RenderCall:   Call,
		RenderResult: Result,
		RenderMeta:   Meta,
	}
}

func (t *Function) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	args, err := tools.DecodeArguments[arguments](raw)
	if err != nil {
		return "", err
	}
	if args.Query == "" {
		return "", fmt.Errorf("%w: query is required", tools.ErrInvalidArguments)
	}
	mode := args.Mode
	if mode == "" {
		mode = "fuzzy"
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 50
	}
	root := t.cwd
	if args.Path != "" {
		root = tools.ResolvePath(t.cwd, args.Path)
	}
	var hits []string
	switch mode {
	case "fuzzy":
		q, err := butil.CompileFuzzy(args.Query, false)
		if err != nil {
			return "", fmt.Errorf("find: %w", err)
		}
		var mu sync.Mutex
		var matches []butil.PathMatch
		if err := butil.RunFuzzyPath([]string{root}, q, butil.FuzzyPathOptions{}, func(m butil.PathMatch) {
			mu.Lock()
			matches = append(matches, m)
			mu.Unlock()
		}); err != nil {
			return "", fmt.Errorf("find: %w", err)
		}
		sort.Slice(matches, func(i, j int) bool {
			if matches[i].Score != matches[j].Score {
				return matches[i].Score > matches[j].Score
			}
			return matches[i].Path < matches[j].Path
		})
		for _, m := range matches {
			hits = append(hits, m.Path)
		}
	case "glob", "fixed":
		opt := butil.BFDOptions{Pattern: args.Query, Fixed: mode == "fixed", SortPath: true}
		if args.Ext != "" {
			opt.Ext = strings.Split(args.Ext, ",")
		}
		if err := butil.RunBFD([]string{root}, opt, func(p string) { hits = append(hits, p) }); err != nil {
			return "", fmt.Errorf("find: %w", err)
		}
	default:
		return "", fmt.Errorf("%w: mode must be fuzzy, glob, or fixed", tools.ErrInvalidArguments)
	}
	if args.Ext != "" && mode == "fuzzy" {
		exts := strings.Split(args.Ext, ",")
		filtered := hits[:0]
		for _, h := range hits {
			if hasExt(h, exts) {
				filtered = append(filtered, h)
			}
		}
		hits = filtered
	}
	total := len(hits)
	shown := hits
	if total > limit {
		shown = hits[:limit]
	}
	return format(args.Query, mode, limit, total, shown, root), nil
}

func format(query, mode string, limit, total int, shown []string, root string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d files · %q · %s", total, query, mode)
	if total == 0 {
		return b.String()
	}
	b.WriteString("\n")
	groups := map[string][]string{}
	var dirs []string
	for _, p := range shown {
		d := filepath.Dir(p)
		if _, ok := groups[d]; !ok {
			dirs = append(dirs, d)
		}
		groups[d] = append(groups[d], filepath.Base(p))
	}
	sort.Strings(dirs)
	for i, d := range dirs {
		if i > 0 {
			b.WriteString("\n")
		}
		files := groups[d]
		rel := d
		if r, err := filepath.Rel(root, d); err == nil && r != "." {
			rel = r
		}
		if rel == "." {
			rel = "./"
		}
		if len(files) == 1 {
			fmt.Fprintf(&b, "%s\n  %s\n", rel, files[0])
		} else {
			fmt.Fprintf(&b, "%s/ (%d)\n", strings.TrimSuffix(rel, "/"), len(files))
			for _, f := range files {
				fmt.Fprintf(&b, "  %s\n", f)
			}
		}
	}
	if total > len(shown) {
		fmt.Fprintf(&b, "+%d more (limit=%d) — narrow query/path or raise limit\n", total-len(shown), limit)
	}
	return strings.TrimRight(b.String(), "\n")
}

func hasExt(p string, exts []string) bool {
	for _, e := range exts {
		if strings.HasSuffix(p, "."+e) {
			return true
		}
	}
	return false
}

func splitLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
