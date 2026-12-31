package threads

import (
	"strings"

	"github.com/bluespada/ranch/pkg/rentest"
)

// waitHeader waits for want on screen with each line's runs of spaces joined
// into one, so an expectation reads without counting the padding the
// right-aligned expand hint adds.
func waitHeader(h *rentest.Handle, want string) bool {
	return h.WaitFor(func() bool { return strings.Contains(collapseSpaces(h.Text()), collapseSpaces(want)) })
}

// collapseSpaces keeps each line and joins its runs of spaces into one.
func collapseSpaces(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}
	return strings.Join(lines, "\n")
}
