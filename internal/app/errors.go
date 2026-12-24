package app

import "errors"

var (
	// ErrNoModel reports that no model reference was configured or passed.
	ErrNoModel = errors.New("app: no model configured")
	// ErrInvalidModelRef reports a model reference without provider/model form.
	ErrInvalidModelRef = errors.New("app: invalid model reference")
	// ErrProviderNotFound reports a provider id missing from models.json.
	ErrProviderNotFound = errors.New("app: provider not found")
	// ErrModelNotFound reports a model id missing from the provider entry.
	ErrModelNotFound = errors.New("app: model not found")
	// ErrUnknownWireAPI reports a provider wireApi without a compat client.
	ErrUnknownWireAPI = errors.New("app: unknown wire api")
	// ErrEnvNotSet reports a $NAME value whose environment variable is unset.
	ErrEnvNotSet = errors.New("app: environment variable not set")
	// ErrInvalidEffort reports an effort level outside the accepted set.
	ErrInvalidEffort = errors.New("app: invalid effort level")
)
