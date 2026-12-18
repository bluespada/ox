package config

import "errors"

var (
	// ErrInvalidSettings reports a settings.json value that fails validation.
	ErrInvalidSettings = errors.New("config: invalid settings")
	// ErrInvalidModels reports a models.json value that fails validation.
	ErrInvalidModels = errors.New("config: invalid models")
	// ErrInvalidKey reports a malformed dotted setting key.
	ErrInvalidKey = errors.New("config: invalid key")
)
