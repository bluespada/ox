package mention

import (
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ignoreNames are the ignore files read in every directory, in order. A rule
// in a later file overrides an earlier one; rules in a nested directory
// override its parents.
var ignoreNames = []string{".gitignore", ".ignore", ".aiignore", ".rgignore"}

// ignoreRule is one pattern read from an ignore file based at base. segs
// holds an anchored pattern split on "/" so matching does not re-split it on
// every path.
type ignoreRule struct {
	base     string
	pattern  string
	segs     []string
	glob     bool
	negated  bool
	dirOnly  bool
	anchored bool
}

// ignoreRulesIn reads the ignore files directly under dir and the repository's
// .git/info/exclude when dir is a repository root.
func ignoreRulesIn(dir string) []ignoreRule {
	var rules []ignoreRule
	for _, name := range ignoreNames {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		rules = append(rules, parseIgnore(dir, string(data))...)
	}
	if data, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude")); err == nil {
		rules = append(rules, parseIgnore(dir, string(data))...)
	}
	return rules
}

// parseIgnore turns one ignore file into ordered rules. It understands
// comments, negation, trailing-slash directory patterns, anchored patterns,
// and * ? [] ** globs.
func parseIgnore(base, text string) []ignoreRule {
	var rules []ignoreRule
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		negated := strings.HasPrefix(line, "!")
		if negated {
			line = line[1:]
		}
		dirOnly := strings.HasSuffix(line, "/")
		if dirOnly {
			line = strings.TrimSuffix(line, "/")
		}
		anchored := strings.HasPrefix(line, "/") || strings.Contains(line, "/")
		line = strings.TrimPrefix(line, "/")
		if line == "" {
			continue
		}
		rule := ignoreRule{
			base:     base,
			pattern:  line,
			glob:     strings.ContainsAny(line, "*?["),
			negated:  negated,
			dirOnly:  dirOnly,
			anchored: anchored,
		}
		if anchored {
			rule.segs = strings.Split(line, "/")
		}
		rules = append(rules, rule)
	}
	return rules
}

// ignored reports whether full is ignored by the ordered rules, where the last
// matching rule wins. Paths outside a rule's base never match it.
func ignored(full string, isDir bool, rules []ignoreRule) bool {
	if len(rules) == 0 {
		return false
	}
	name := path.Base(filepath.ToSlash(full))
	result := false
	for _, rule := range rules {
		if rule.dirOnly && !isDir {
			continue
		}
		if rule.matches(full, name) {
			result = !rule.negated
		}
	}
	return result
}

// relUnder returns full relative to base as a slash path, and false when full
// is not strictly under base. It compares string prefixes instead of calling
// filepath.Rel, which dominated the walk profile.
func relUnder(base, full string) (string, bool) {
	if base == "/" {
		if len(full) > 1 && full[0] == '/' {
			return full[1:], true
		}
		return "", false
	}
	if len(full) <= len(base)+1 || !strings.HasPrefix(full, base) || full[len(base)] != '/' {
		return "", false
	}
	return full[len(base)+1:], true
}

func (r ignoreRule) matches(full, name string) bool {
	if !r.anchored {
		if !r.glob {
			return name == r.pattern
		}
		return globMatch(r.pattern, name)
	}
	rel, ok := relUnder(r.base, full)
	if !ok {
		return false
	}
	if !r.glob {
		return rel == r.pattern
	}
	return matchSegments(r.segs, strings.Split(rel, "/"))
}

// globMatch is path.Match with a fast path for the common single-star pattern
// such as *.log or build-*, which needs no pattern compiler.
func globMatch(pattern, name string) bool {
	if i := strings.IndexByte(pattern, '*'); i >= 0 && strings.Count(pattern, "*") == 1 &&
		!strings.ContainsAny(pattern, "?[\\") {
		prefix, suffix := pattern[:i], pattern[i+1:]
		return len(name) >= len(prefix)+len(suffix) &&
			strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix)
	}
	ok, err := path.Match(pattern, name)
	return err == nil && ok
}

// matchSegments matches a slash-separated glob where ** spans any number of
// path segments.
func matchSegments(pattern, name []string) bool {
	if len(pattern) == 0 {
		return len(name) == 0
	}
	if pattern[0] == "**" {
		if matchSegments(pattern[1:], name) {
			return true
		}
		return len(name) > 0 && matchSegments(pattern, name[1:])
	}
	if len(name) == 0 {
		return false
	}
	if !globMatch(pattern[0], name[0]) {
		return false
	}
	return matchSegments(pattern[1:], name[1:])
}
