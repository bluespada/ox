package config

import "errors"

var (
	// ErrInvalidSettings reports a settings.json value that fails validation.
	ErrInvalidSettings = errors.New("config: invalid settings")
	// ErrInvalidModels reports a models.json value that fails validation.
	ErrInvalidModels = errors.New("config: invalid models")
	// ErrInvalidCredentials reports a malformed credential in auth.json.
	ErrInvalidCredentials = errors.New("config: invalid credentials")
	// ErrInvalidKey reports a malformed dotted setting key.
	ErrInvalidKey = errors.New("config: invalid key")
)

// Compaction validation formats.
const (
	msgCompactionTriggerPercent = "compaction triggerPercent %d must be 0-95"
	msgCompactionKeepRecent     = "negative compaction keepRecentTokens"
	msgCompactionModelRef       = "compaction model %q must be <provider-id>/<model-id>"
	msgCompactionEffort         = "compaction effort %q is not an accepted level"
)
