package state

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/components/completion"
)

// Completions is the shared completion picker state. The composer drives its
// query through the draft and caret; the completion menu reads the candidates
// and the selected row. A package-level store is fine because the picker is
// one per screen and rarely written.
var Completions = ranch.NewStore(completion.State{})
