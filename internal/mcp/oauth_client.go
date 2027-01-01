package mcp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/bluespada/ox/internal/auth"
	"github.com/bluespada/ox/internal/config"
)

// defaultCredentialStore is the process-wide ox resolver, nil when none can be
// built so a server without OAuth still connects.
func defaultCredentialStore() CredentialStore {
	return auth.DefaultResolver()
}

// credentialID is the key one server's sign-in is stored under. It carries the
// URL so two servers on the same endpoint share one sign-in and one name on
// two endpoints does not.
func credentialID(cfg *config.MCPServer) string {
	if cfg == nil {
		return ""
	}
	if cfg.URL == "" {
		return "mcp:" + cfg.Name
	}
	return "mcp:" + cfg.Name + "@" + cfg.URL
}

// legacyCredentialID is the key earlier releases stored a sign-in under, kept
// so a sign-in made before the URL joined the key still resolves.
func legacyCredentialID(cfg *config.MCPServer) string {
	if cfg == nil {
		return ""
	}
	return "mcp:" + cfg.Name
}

// resolveCredential reads the stored sign-in for one server, falling back to
// the legacy key once and migrating it on the next write.
func resolveCredential(store CredentialStore, cfg *config.MCPServer) (config.Credential, bool, error) {
	if store == nil {
		return config.Credential{}, false, nil
	}
	cred, ok, err := store.ResolveCredential(credentialID(cfg), "")
	if err != nil || ok {
		return cred, ok, err
	}
	return store.ResolveCredential(legacyCredentialID(cfg), "")
}

// knownClient reads the client the stored sign-in was issued to, so a refresh
// reuses it instead of registering a new one. Absence is the zero client.
func knownClient(cfg *config.MCPServer, store CredentialStore) oauthClient {
	cred, ok, err := resolveCredential(store, cfg)
	if err != nil || !ok || cred.Type != config.TypeOAuth {
		return oauthClient{}
	}
	return oauthClient{id: cred.ClientID, secret: cred.ClientSecret}
}

// oauthHandler serves one server's OAuth credentials to the transport. A 401
// mid-session refreshes with the refresh token; a refresh that fails surfaces
// as a sign-in requirement instead of a retry loop.
type oauthHandler struct {
	cfg         *config.MCPServer
	store       CredentialStore
	client      *http.Client
	meta        *oauthMeta
	tokens      *refreshingSource
	authorizing bool
}

// newOAuthHandler returns nil when the server neither needs sign-in nor is
// configured for OAuth, so a plain bearer server keeps the fixed header path.
func newOAuthHandler(cfg *config.MCPServer, store CredentialStore) *oauthHandler {
	if cfg == nil || cfg.Transport != config.TransportHTTP {
		return nil
	}
	if !usesOAuth(cfg) {
		return nil
	}
	return &oauthHandler{
		cfg:    cfg,
		store:  store,
		client: &http.Client{Timeout: 20 * time.Second},
	}
}

// usesOAuth reports whether the server authenticates with OAuth: a remote
// entry without a fixed Authorization header and without auth.provider.
func usesOAuth(cfg *config.MCPServer) bool {
	if cfg.Transport != config.TransportHTTP || cfg.AuthProvider != "" {
		return false
	}
	for name := range cfg.Headers {
		if strings.EqualFold(name, "Authorization") {
			return false
		}
	}
	return cfg.OAuth
}

// TokenSource hands the transport a source that returns the stored access
// token and refreshes it when it expires.
func (h *oauthHandler) TokenSource(ctx context.Context) (oauth2.TokenSource, error) {
	cred, ok, err := resolveCredential(h.store, h.cfg)
	if err != nil {
		return nil, err
	}
	if !ok || cred.Type != config.TypeOAuth {
		return nil, nil //nolint:nilnil // no stored sign-in means no token source, not an error
	}
	h.tokens = &refreshingSource{handler: h, cred: cred}
	return h.tokens, nil
}

// Authorize answers a 401 or 403. It refreshes once with the refresh token
// when the stored access token is stale, and otherwise reports that the server
// needs a sign-in, so the transport stops instead of retrying.
func (h *oauthHandler) Authorize(ctx context.Context, req *http.Request, resp *http.Response) error {
	if resp != nil && resp.Body != nil {
		drainAndClose(resp.Body)
	}
	if h.authorizing {
		return signInRequiredError{h.cfg.Name}
	}
	h.authorizing = true
	defer func() { h.authorizing = false }()
	if h.tokens == nil {
		return signInRequiredError{h.cfg.Name}
	}
	if err := h.tokens.refresh(ctx); err != nil {
		return signInRequiredError{h.cfg.Name}
	}
	if h.tokens.cred.Access == "" {
		return signInRequiredError{h.cfg.Name}
	}
	h.authorizing = false
	return nil
}

// signInRequiredError marks a server whose credentials are missing or refused,
// which is what tells a needs-login status apart from a failed connection.
type signInRequiredError struct {
	name string
}

func (e signInRequiredError) Error() string {
	return fmt.Sprintf("mcp: server %q needs login", e.name)
}

// refreshingSource is the oauth2.TokenSource over one stored credential. It
// refreshes against the token endpoint with the refresh token and writes the
// new credential back through the store.
type refreshingSource struct {
	handler *oauthHandler
	cred    config.Credential
}

// Token returns the stored access token, refreshing first when it has expired.
func (r *refreshingSource) Token() (*oauth2.Token, error) {
	if r.cred.Access == "" || expired(&r.cred, time.Now()) {
		if err := r.refresh(context.Background()); err != nil {
			return nil, err
		}
	}
	return credentialToken(&r.cred), nil
}

// refreshClient is the client the stored refresh token was issued to, falling
// back to the handler's own registration when the credential carries none.
func (r *refreshingSource) refreshClient() oauthClient {
	return oauthClient{id: r.cred.ClientID, secret: r.cred.ClientSecret}
}

// refresh exchanges the refresh token for a fresh access token and stores it.
func (r *refreshingSource) refresh(ctx context.Context) error {
	if r.cred.Refresh == "" {
		return fmt.Errorf("mcp: server %q: no refresh token", r.handler.cfg.Name)
	}
	meta, err := r.handler.discover(ctx, r.refreshClient())
	if err != nil {
		return err
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", r.cred.Refresh)
	form.Set("client_id", meta.clientID)
	if meta.resource != "" {
		form.Set("resource", meta.resource)
	}
	tok, err := postToken(ctx, meta.token, form, meta.clientID, meta.clientSecret, r.handler.client)
	if err != nil {
		return err
	}
	if tok.Refresh == "" {
		tok.Refresh = r.cred.Refresh
	}
	// Keep the client the tokens belong to: the next refresh needs the same
	// client_id, and a credential saved before this field existed gains it here.
	tok.ClientID, tok.ClientSecret = meta.clientID, meta.clientSecret
	r.cred = tok
	if r.handler.store != nil {
		if err := r.handler.store.SaveCredential(credentialID(r.handler.cfg), &tok); err != nil {
			logScope.Warnf("oauth store server=%q err=%q", r.handler.cfg.Name, err.Error())
		}
	}
	return nil
}

// discover resolves and caches the authorization server metadata. A
// configured authServerMetadataUrl is trusted instead of discovery. The
// stored sign-in's client is reused, so a refresh sends the client_id the
// refresh token was issued to.
func (h *oauthHandler) discover(ctx context.Context, known oauthClient) (*oauthMeta, error) {
	if h.meta != nil {
		return h.meta, nil
	}
	meta, err := discoverOAuth(ctx, h.cfg, &challengeInfo{}, callbackURI(h.cfg), known, h.client)
	if err != nil {
		return nil, err
	}
	h.meta = meta
	return meta, nil
}

// expired reports whether the credential's expiry is in the past. A credential
// without an expiry never expires.
func expired(cred *config.Credential, now time.Time) bool {
	return cred.Expires > 0 && now.Unix() >= cred.Expires
}

// credentialToken turns a stored credential into the oauth2 token the
// transport sends.
func credentialToken(cred *config.Credential) *oauth2.Token {
	tok := &oauth2.Token{
		AccessToken:  cred.Access,
		RefreshToken: cred.Refresh,
		TokenType:    "Bearer",
	}
	if cred.Expires > 0 {
		tok.Expiry = time.Unix(cred.Expires, 0)
	}
	return tok
}

// callbackURI is the redirect the OAuth flow uses: the configured callbackUrl,
// or http://127.0.0.1:<port>/callback with the configured port, or a free one.
func callbackURI(cfg *config.MCPServer) string {
	if o := cfg.OAuthConfig; o != nil {
		if o.CallbackURL != "" {
			return o.CallbackURL
		}
		if o.CallbackPort > 0 {
			return fmt.Sprintf("http://127.0.0.1:%d/callback", o.CallbackPort)
		}
	}
	if l, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
		port := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		return fmt.Sprintf("http://127.0.0.1:%d/callback", port)
	}
	return "http://127.0.0.1:8765/callback"
}
