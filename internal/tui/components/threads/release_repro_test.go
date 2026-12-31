package threads

import (
	"testing"

	"github.com/bluespada/ranch-ui-kit/components"
)

func TestShouldNotPanicWhenReleasingUnusedMarkdown(t *testing.T) {
	doc := &components.Markdown{}
	releaseDocs([]*components.Markdown{doc})
}
