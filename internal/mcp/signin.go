package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bluespada/ox/internal/config"
)

// PromptForServer binds the loopback listener first so the redirect URI is
// settled before SignInVerb discovers endpoints. showURL receives the
// authorize URL when the flow reaches the browser step.
func PromptForServer(cfg *config.MCPServer, showURL func(string)) (Prompt, *RedirectListener, error) {
	listener, err := RedirectListenerFor(cfg)
	if err != nil {
		return Prompt{}, nil, err
	}
	return Prompt{
		RedirectURI: listener.URL(),
		ShowURL:     showURL,
		Redirect: func(ctx context.Context, authURL string) (string, error) {
			if showURL != nil {
				showURL(authURL)
			}
			OpenBrowser(authURL)
			return listener.Await(ctx)
		},
	}, listener, nil
}

// StartSignIn runs one OAuth sign-in in the background for a server. It is
// single-flight per server through the Manager collector: a second start
// while signingIn is set publishes over it, and the entry flag is only true
// while the collector holds it, so callers check the published state first.
// The credential store nil check is the synchronous gate.
func (s *Shared) StartSignIn(name string) error {
	if s == nil {
		return fmt.Errorf("mcp: not configured")
	}
	st, ok := s.serverState(name)
	if !ok {
		return fmt.Errorf("mcp: unknown server %q", name)
	}
	if st.AuthURL != "" || st.Status == StatusSigningIn {
		return fmt.Errorf("mcp: server %q is already signing in", name)
	}
	cfg := st.Config
	if cfg.Transport != config.TransportHTTP {
		return fmt.Errorf("mcp: server %q is not remote, so it has no OAuth sign-in", name)
	}
	if !cfg.OAuth {
		return fmt.Errorf("mcp: server %q has oauth disabled", name)
	}
	mgr := s.manager()
	if mgr == nil {
		return fmt.Errorf("mcp: not configured")
	}
	store := s.credStore()
	if store == nil {
		return fmt.Errorf("mcp: server %q has no credential store", name)
	}
	go s.runSignIn(mgr, cfg, store)
	return nil
}

func (s *Shared) runSignIn(mgr *Manager, cfg config.MCPServer, store CredentialStore) {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Minute)
	defer cancel()
	prompt, listener, err := PromptForServer(&cfg, func(url string) {
		mgr.setSignIn(cfg.Name, url, true, StatusSigningIn, "")
	})
	if err != nil {
		mgr.setSignIn(cfg.Name, "", false, StatusNeedsAuth, mgr.opts.Redactor.Text(err.Error()))
		return
	}
	defer listener.Close()
	if _, err := SignInVerb(ctx, &cfg, store, prompt); err != nil {
		status := statusForErr(err)
		if status != StatusNeedsAuth {
			status = StatusNeedsAuth
		}
		mgr.setSignIn(cfg.Name, "", false, status, mgr.opts.Redactor.Text(err.Error()))
		return
	}
	mgr.setSignIn(cfg.Name, "", false, "", "")
	mgr.Reconnect(cfg.Name)
}

func (s *Shared) credStore() CredentialStore {
	if s.auth != nil {
		if cs, ok := s.auth.(CredentialStore); ok {
			return cs
		}
	}
	return defaultCredentialStore()
}

// SetToken stores a pasted API token for one server and reconnects it. The
// token is stored through the credential store under the server's credential
// ID and is never written to mcp.json or logged.
func (s *Shared) SetToken(name, token string) error {
	if s == nil {
		return fmt.Errorf("mcp: not configured")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return fmt.Errorf("mcp: server %q: empty token", name)
	}
	st, ok := s.serverState(name)
	if !ok {
		return fmt.Errorf("mcp: unknown server %q", name)
	}
	if st.Config.Transport != config.TransportHTTP {
		return fmt.Errorf("mcp: server %q is not remote, so it takes no token", name)
	}
	store := s.credStore()
	if store == nil {
		return fmt.Errorf("mcp: server %q has no credential store", name)
	}
	cred := &config.Credential{Type: config.TypeAPIKey, Key: token}
	if err := store.SaveCredential(st.Config.CredentialID(), cred); err != nil {
		logScope.Warnf("token store server=%q err=%q", name, err.Error())
		return fmt.Errorf("mcp: server %q: store token: %w", name, err)
	}
	if mgr := s.manager(); mgr != nil {
		mgr.opts.Redactor.Add(token)
		mgr.Reconnect(name)
	}
	return nil
}
