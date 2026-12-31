package mcp

import (
	"sort"
	"strings"
	"sync/atomic"
)

const redacted = "[redacted]"

// Redactor masks registered secrets. The table is published as an immutable
// slice swapped via CAS; no lock guards it.
type Redactor struct {
	table atomic.Pointer[[]string]
}

// NewRedactor returns a Redactor over the given secrets.
func NewRedactor(secrets ...string) *Redactor {
	r := &Redactor{}
	r.Add(secrets...)
	return r
}

// Add registers secrets, skipping empties and duplicates.
func (r *Redactor) Add(secrets ...string) {
	if r == nil {
		return
	}
	for {
		held := r.table.Load()
		current := r.load()
		var added []string
		for _, s := range secrets {
			if s == "" || containsStr(current, s) || containsStr(added, s) {
				continue
			}
			added = append(added, s)
		}
		if len(added) == 0 {
			return
		}
		next := make([]string, 0, len(current)+len(added))
		next = append(next, current...)
		next = append(next, added...)
		sort.Slice(next, func(i, j int) bool { return len(next[i]) > len(next[j]) })
		if r.table.CompareAndSwap(held, &next) {
			return
		}
	}
}

func (r *Redactor) load() []string {
	if r == nil {
		return nil
	}
	if t := r.table.Load(); t != nil {
		return *t
	}
	return nil
}

// Text replaces every registered secret and any bearer token in text.
func (r *Redactor) Text(text string) string {
	if r == nil {
		return text
	}
	out := text
	for _, s := range r.load() {
		out = strings.ReplaceAll(out, s, redacted)
	}
	return maskBearer(out)
}

func maskBearer(text string) string {
	lower := strings.ToLower(text)
	out := text
	search := 0
	for {
		i := strings.Index(lower[search:], "bearer ")
		if i < 0 {
			break
		}
		start := search + i + len("bearer ")
		end := start
		for end < len(out) && out[end] != ' ' && out[end] != '"' && out[end] != '\'' && out[end] != ',' {
			end++
		}
		if end > start {
			out = out[:start] + redacted + out[end:]
			lower = strings.ToLower(out)
			search = start + len(redacted)
			continue
		}
		search = start
	}
	return out
}

func containsStr(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
