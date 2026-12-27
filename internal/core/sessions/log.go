package sessions

import "github.com/bluespada/ox/internal/logger"

// Scopes for the session store, kernel, and storage backends.
var (
	storeLog   = logger.NewScope("sessions/store")
	sessionLog = logger.NewScope("sessions/kernel")
	storageLog = logger.NewScope("sessions/storage")
)
