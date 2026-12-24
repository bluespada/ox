package sessions

import (
	"context"
	"strings"
)

// Model returns the model reference the session was last set to, or "" when
// it never chose one and follows the configured default.
func (s *Store) Model() string { return s.model }

// Effort returns the reasoning effort the session was last set to, or "" when
// it never chose one and follows the configured default.
func (s *Store) Effort() string { return s.effort }

// SetSessionSettings records the model and reasoning effort chosen for this
// session in the meta doc, so a resume restores them. Either may be empty to
// clear the override and fall back to the configured default.
func (s *Store) SetSessionSettings(model, effort string) error {
	model = strings.TrimSpace(model)
	effort = strings.TrimSpace(effort)
	if s.opts.ReadOnly {
		return ErrReadOnly
	}
	err := s.session.Commit(context.Background(), func(tx *Tx) error {
		doc, err := tx.SessionDoc(sessionMetaDefinition, "", nil)
		if err != nil {
			return err
		}
		if doc.Value == nil {
			doc.Value = JSONObject{}
		}
		if model == "" {
			delete(doc.Value, "model")
		} else {
			doc.Value["model"] = model
		}
		if effort == "" {
			delete(doc.Value, "effort")
		} else {
			doc.Value["effort"] = effort
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.model = model
	s.effort = effort
	return nil
}
