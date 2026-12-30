package tui

import (
	"context"
	"time"
)

// drainQueue moves every queued prompt back into the composer as the draft,
// replacing what was typed there, so the user can edit it before resending.
func (a *App) drainQueue() {
	client := a.currentClient()
	if client == nil {
		a.Threads.AppendError("not connected to daemon")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		text, err := client.DrainQueue(ctx, a.sessionID())
		if err != nil {
			a.Threads.AppendError(err.Error())
			return
		}
		if text == "" {
			return
		}
		draft := a.Composer.Draft()
		a.Composer.Replace(0, len(draft), text)
	}()
}
