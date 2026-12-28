package edit

import (
	"fmt"
	"strconv"
	"strings"
)

type hunkLine struct {
	kind byte
	text string
}

type hunk struct {
	oldStart int
	oldCount int
	newStart int
	newCount int
	lines    []hunkLine
}

// applyUnifiedPatch applies unified diff hunks to content. File headers
// (---, +++, diff, index) are ignored; the target file is chosen by the caller.
func applyUnifiedPatch(content, patch string) (string, error) {
	hunks, err := parseUnifiedPatch(patch)
	if err != nil {
		return "", err
	}
	trailingNewline := strings.HasSuffix(content, "\n") || content == ""
	text := strings.TrimSuffix(content, "\n")
	var lines []string
	if text != "" || content == "\n" {
		lines = strings.Split(text, "\n")
	}
	result := make([]string, 0, len(lines))
	consumed := 0
	for _, current := range hunks {
		index := current.oldStart - 1
		if current.oldCount == 0 {
			index = current.oldStart
		}
		if index < consumed || index > len(lines) {
			return "", fmt.Errorf("edit_patch: hunk at line %d is out of range", current.oldStart)
		}
		result = append(result, lines[consumed:index]...)
		position := index
		for _, line := range current.lines {
			switch line.kind {
			case ' ':
				if position >= len(lines) || lines[position] != line.text {
					return "", fmt.Errorf("edit_patch: context mismatch at line %d", position+1)
				}
				result = append(result, lines[position])
				position++
			case '-':
				if position >= len(lines) || lines[position] != line.text {
					return "", fmt.Errorf("edit_patch: removal mismatch at line %d", position+1)
				}
				position++
			case '+':
				result = append(result, line.text)
			}
		}
		consumed = position
	}
	result = append(result, lines[consumed:]...)
	output := strings.Join(result, "\n")
	if trailingNewline && len(result) > 0 {
		output += "\n"
	}
	return output, nil
}

func parseUnifiedPatch(patch string) ([]hunk, error) {
	lines := strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n")
	var hunks []hunk
	var current *hunk
	for _, line := range lines {
		if strings.HasPrefix(line, "@@") {
			if current != nil {
				hunks = append(hunks, *current)
			}
			parsed, err := parseHunkHeader(line)
			if err != nil {
				return nil, err
			}
			current = &parsed
			continue
		}
		if current == nil || line == "" || strings.HasPrefix(line, "\\") {
			continue
		}
		kind := line[0]
		if kind != ' ' && kind != '-' && kind != '+' {
			return nil, fmt.Errorf("edit_patch: unexpected patch line %q", line)
		}
		current.lines = append(current.lines, hunkLine{kind: kind, text: line[1:]})
	}
	if current != nil {
		hunks = append(hunks, *current)
	}
	if len(hunks) == 0 {
		return nil, fmt.Errorf("edit_patch: patch has no hunks")
	}
	return hunks, nil
}

func parseHunkHeader(line string) (hunk, error) {
	rest := strings.TrimPrefix(line, "@@")
	end := strings.Index(rest, "@@")
	if end < 0 {
		return hunk{}, fmt.Errorf("edit_patch: malformed hunk header %q", line)
	}
	fields := strings.Fields(rest[:end])
	if len(fields) != 2 {
		return hunk{}, fmt.Errorf("edit_patch: malformed hunk header %q", line)
	}
	oldStart, oldCount, err := parseRange(fields[0], '-')
	if err != nil {
		return hunk{}, fmt.Errorf("edit_patch: malformed hunk header %q: %w", line, err)
	}
	newStart, newCount, err := parseRange(fields[1], '+')
	if err != nil {
		return hunk{}, fmt.Errorf("edit_patch: malformed hunk header %q: %w", line, err)
	}
	return hunk{oldStart: oldStart, oldCount: oldCount, newStart: newStart, newCount: newCount}, nil
}

func parseRange(field string, sign byte) (start, count int, err error) {
	if len(field) < 2 || field[0] != sign {
		return 0, 0, fmt.Errorf("invalid range %q", field)
	}
	startText, countText, hasCount := strings.Cut(field[1:], ",")
	start, err = strconv.Atoi(startText)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid range start %q", field)
	}
	count = 1
	if hasCount {
		count, err = strconv.Atoi(countText)
		if err != nil {
			return 0, 0, fmt.Errorf("invalid range count %q", field)
		}
	}
	return start, count, nil
}
