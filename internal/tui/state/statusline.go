package state

import "github.com/bluespada/ranch"

// OverlayState is the shared footer overlay state. A component that takes over
// the footer rows (a completion picker, a dialog) stores the element to draw
// in place of the status line; Version bumps so the status line repaints on
// every replacement.
type OverlayState struct {
	Element ranch.Element
	Version uint64
}

// StatusOverlay is the package-level store for the footer overlay. Writes go
// through the statusline helpers so the overlay stays one transition.
var StatusOverlay = ranch.NewStore(OverlayState{})
