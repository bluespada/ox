package app

import (
	"errors"

	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/providers"
)

var (
	// errSessionNotFound reports a /resume argument that matched no session.
	errSessionNotFound = errors.New("no session matched")
	// errSessionAmbiguous reports a /resume query matching more than one.
	errSessionAmbiguous = errors.New("more than one session matched")
	// ErrNoModel reports that no model reference was configured or passed.
	ErrNoModel = errors.New("app: no model configured")
	// ErrInvalidModelRef reports a model reference without provider/model form.
	ErrInvalidModelRef = errors.New("app: invalid model reference")
	// ErrProviderNotFound reports a provider id missing from models.json.
	ErrProviderNotFound = errors.New("app: provider not found")
	// ErrModelNotFound reports a model id missing from the provider entry.
	ErrModelNotFound = errors.New("app: model not found")
	// ErrUnknownWireAPI reports a provider wireApi without a compat client.
	ErrUnknownWireAPI = providers.ErrUnknownWireAPI
	// ErrEnvNotSet reports a $NAME value whose environment variable is unset.
	ErrEnvNotSet = errors.New("app: environment variable not set")
	// ErrInvalidEffort reports an effort level outside the accepted set.
	ErrInvalidEffort = errors.New("app: invalid effort level")
	// ErrCompactionTruncated reports a summary stopped at the token limit.
	ErrCompactionTruncated = errors.New("compaction: summary is incomplete")
	// ErrCompactionToolCall reports a summarization that tried to call a tool.
	ErrCompactionToolCall = errors.New("compaction: summarization attempted to call a tool")
	// ErrCompactionEmpty reports a summarization with no text.
	ErrCompactionEmpty = errors.New("compaction: empty summary")
	// ErrNoActiveSession reports a compaction before a session exists.
	ErrNoActiveSession = agent.ErrNoActiveSession
	// ErrCompactionRunning reports a compaction requested while one runs.
	ErrCompactionRunning = agent.ErrCompactionRunning
)
