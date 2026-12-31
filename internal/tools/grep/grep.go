// Package grep provides the grep tool: content search grouped by file with
// windowed snippets, so one call shows totals, locations, and context.
package grep

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/bluespada/butil"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

const Name = "grep"

type arguments struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
	Fixed   bool   `json:"fixed"`
	Ext     string `json:"ext"`
	Mode    string `json:"mode"`
	Limit   int    `json:"limit"`
}

type Function struct{ cwd string }

func New(cwd string) []tools.Function { return []tools.Function{&Function{cwd: cwd}} }

func (t *Function) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        Name,
		Description: "Search file contents. Use this tool. Do not use shell rg for content search. Output is grouped by file, windowed around each match, and capped at limit. A raw rg dump costs more tokens. First call with mode=files. It returns counts per file only. Then call with mode=matches for snippets. mode=matches is the default. Binary files are skipped. path defaults to cwd. limit defaults to 100. If output is truncated, narrow pattern, path, or ext first. Raise limit only if you still need more matches.",
		Parameters: []protocol.Property{
			protocol.Required("pattern", "Text or regex to search for.", protocol.String()),
			protocol.Optional("path", "Directory or file to search (default cwd).", protocol.String()),
			protocol.Optional("fixed", "Treat pattern as a literal string.", protocol.Boolean()),
			protocol.Optional("ext", "Comma-separated extension filter without dots, e.g. go,md.", protocol.String()),
			protocol.Optional("mode", "matches or files. Default matches.", protocol.String()),
			protocol.Optional("limit", "Max matches or files returned (default 100).", protocol.Integer()),
		},
		Returns:      protocol.String(),
		RenderCall:   Call,
		RenderResult: Result,
		RenderMeta:   Meta,
	}
}

type hit struct {
	path  string
	line  int
	start int
	end   int
	text  string
}

func (t *Function) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	args, err := tools.DecodeArguments[arguments](raw)
	if err != nil {
		return "", err
	}
	if args.Pattern == "" {
		return "", fmt.Errorf("%w: pattern is required", tools.ErrInvalidArguments)
	}
	mode := args.Mode
	if mode == "" {
		mode = "matches"
	}
	if mode != "matches" && mode != "files" {
		return "", fmt.Errorf("%w: mode must be matches or files", tools.ErrInvalidArguments)
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 100
	}
	root := t.cwd
	if args.Path != "" {
		root = tools.ResolvePath(t.cwd, args.Path)
	}
	pat, err := butil.CompileBGPattern(args.Pattern, args.Fixed)
	if err != nil {
		return "", fmt.Errorf("grep: %w", err)
	}
	scanner := butil.NewBGScanner(butil.BGOptions{BGPattern: pat, LineNumber: true})
	var exts []string
	if args.Ext != "" {
		exts = strings.Split(args.Ext, ",")
	}
	var mu sync.Mutex
	var hits []hit
	err = butil.Walk([]string{root}, butil.WalkOptions{}, func(e butil.WalkEntry) {
		if len(exts) > 0 && !hasExt(e.Path, exts) {
			return
		}
		data, err := os.ReadFile(e.Path)
		if err != nil || isBinary(data) {
			return
		}
		matches := scanner.Scan(data)
		if len(matches) == 0 {
			return
		}
		mu.Lock()
		for _, m := range matches {
			hits = append(hits, hit{path: e.Path, line: m.Line, start: m.Start, end: m.End, text: string(m.Text)})
		}
		mu.Unlock()
	})
	if err != nil {
		return "", fmt.Errorf("grep: %w", err)
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].path != hits[j].path {
			return hits[i].path < hits[j].path
		}
		return hits[i].line < hits[j].line
	})
	return format(hits, mode, limit, root), nil
}

func isBinary(data []byte) bool {
	n := min(len(data), 8192)
	return bytes.IndexByte(data[:n], 0) >= 0
}

func hasExt(p string, exts []string) bool {
	for _, e := range exts {
		if strings.HasSuffix(p, "."+e) {
			return true
		}
	}
	return false
}

func rel(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil {
		return filepath.ToSlash(r)
	}
	return filepath.ToSlash(p)
}

func format(hits []hit, mode string, limit int, root string) string {
	total := len(hits)
	files := 0
	counts := map[string]int{}
	for _, h := range hits {
		if counts[h.path] == 0 {
			files++
		}
		counts[h.path]++
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d matches in %d files", total, files)
	if total == 0 {
		return b.String()
	}
	b.WriteString("\n")
	if mode == "files" {
		paths := make([]string, 0, len(counts))
		for p := range counts {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		shown := paths
		if len(shown) > limit {
			shown = paths[:limit]
		}
		for _, p := range shown {
			fmt.Fprintf(&b, "%s:%d\n", rel(root, p), counts[p])
		}
		if len(paths) > len(shown) {
			fmt.Fprintf(&b, "+%d more (limit=%d) \u2014 narrow pattern/path or raise limit\n", len(paths)-len(shown), limit)
		}
		return strings.TrimRight(b.String(), "\n")
	}
	shown := hits
	if total > limit {
		shown = hits[:limit]
	}
	for i := 0; i < len(shown); {
		j := i
		for j < len(shown) && shown[j].path == shown[i].path {
			j++
		}
		fmt.Fprintf(&b, "%s (%d)\n", rel(root, shown[i].path), counts[shown[i].path])
		for _, h := range shown[i:j] {
			fmt.Fprintf(&b, "  %d: %s\n", h.line, snippet(h))
		}
		i = j
	}
	if total > len(shown) {
		fmt.Fprintf(&b, "+%d more (limit=%d) \u2014 narrow pattern/path or raise limit\n", total-len(shown), limit)
	}
	return strings.TrimRight(b.String(), "\n")
}

const snippetRadius = 60
const snippetMax = 160

// snippet windows the line around the match, folding tabs, so one long
// line costs a bounded number of tokens.
func snippet(h hit) string {
	text := strings.ReplaceAll(h.text, "\t", " ")
	start, end := h.start, h.end
	if start < 0 || end < start || end > len(h.text) {
		start, end = 0, min(len(text), snippetMax)
	}
	lo := max(start-snippetRadius, 0)
	hi := min(end+snippetRadius, len(text))
	if hi-lo > snippetMax {
		hi = lo + snippetMax
	}
	out := text[lo:hi]
	if lo > 0 {
		out = "..." + out
	}
	if hi < len(text) {
		out += "..."
	}
	return out
}

func splitLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
