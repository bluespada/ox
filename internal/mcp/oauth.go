package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/protocol"
)

const oauthClientName = "ox"
const oauthTimeout = 20 * time.Second

// SignInResult reports what one sign-in did.
type SignInResult struct {
	Needed  bool
	Message string
}

// Prompt carries the browser interaction the flow needs.
type Prompt struct {
	RedirectURI string
	ShowURL     func(url string)
	Redirect    func(ctx context.Context, authURL string) (string, error)
}

// SignInVerb runs the authorization-code flow for one server and stores
// the token through auth. It discovers endpoints from the challenge, so no
// endpoint is hardcoded. A server that never challenges needs no sign-in.
func SignInVerb(ctx context.Context, cfg *config.MCPServer, store CredentialStore, prompt Prompt) (SignInResult, error) {
	if cfg.Transport != config.TransportHTTP {
		return SignInResult{}, fmt.Errorf("mcp: server %q is not remote, so it has no OAuth sign-in", cfg.Name)
	}
	if prompt.ShowURL == nil || prompt.Redirect == nil || prompt.RedirectURI == "" {
		return SignInResult{}, fmt.Errorf("mcp: server %q sign-in needs a prompt and redirect URI", cfg.Name)
	}
	if !cfg.OAuth {
		return SignInResult{}, fmt.Errorf("mcp: server %q has oauth disabled", cfg.Name)
	}
	client := &http.Client{Timeout: oauthTimeout}
	ch, asked, err := probeChallenge(ctx, cfg.URL, client)
	if err != nil {
		logScope.Warnf("oauth probe server=%q err=%q", cfg.Name, err.Error())
		return SignInResult{}, err
	}
	if !asked {
		logScope.Infof("oauth server=%q no authorization asked", cfg.Name)
		return SignInResult{Needed: false, Message: "the server did not ask for authorization"}, nil
	}
	logScope.Debugf("oauth challenge server=%q scope=%q has-resource-metadata=%t", cfg.Name, ch.scope, ch.resourceMetadata != "")
	meta, err := discoverOAuth(ctx, cfg, ch, prompt.RedirectURI, knownClient(cfg, store), client)
	if err != nil {
		logScope.Warnf("oauth discover server=%q err=%q", cfg.Name, err.Error())
		return SignInResult{}, err
	}
	verifier := randomToken()
	challenge := pkceChallenge(verifier)
	state := randomToken()
	scope := oauthScopeFor(cfg, ch.scope)
	authURL := meta.authorizeURL(meta.clientID, prompt.RedirectURI, challenge, state, scope, cfg)
	raw, err := prompt.Redirect(ctx, authURL)
	if err != nil {
		return SignInResult{}, err
	}
	code, gotState, err := CodeFromRedirect(raw)
	if err != nil {
		return SignInResult{}, err
	}
	if gotState != state {
		logScope.Warnf("oauth state mismatch server=%q", cfg.Name)
		return SignInResult{}, fmt.Errorf("mcp: oauth: state mismatch")
	}
	tok, err := exchangeCode(ctx, meta, code, prompt.RedirectURI, verifier, client)
	if err != nil {
		logScope.Warnf("oauth exchange server=%q err=%q", cfg.Name, err.Error())
		return SignInResult{}, err
	}
	tok.ClientID, tok.ClientSecret = meta.clientID, meta.clientSecret
	if err := store.SaveCredential(credentialID(cfg), &tok); err != nil {
		logScope.Warnf("oauth store server=%q err=%q", cfg.Name, err.Error())
		return SignInResult{}, err
	}
	logScope.Infof("oauth signed-in server=%q expires=%d", cfg.Name, tok.Expires)
	return SignInResult{Needed: true, Message: "signed in to " + cfg.Name}, nil
}

// CredentialStore is the typed save seam (auth.Resolver satisfies it).
type CredentialStore interface {
	SaveCredential(providerID string, cred *config.Credential) error
	ResolveCredential(providerID, cfgKey string) (config.Credential, bool, error)
}

type challengeInfo struct {
	resourceMetadata string
	scope            string
}

type oauthMeta struct {
	authorize    string
	token        string
	registration string
	clientID     string
	clientSecret string
	resource     string
}

// oauthClient is the OAuth client the stored tokens were issued to. A refresh
// token is bound to the client that requested it, so the same one must be sent
// again on refresh or the authorization server rejects the grant.
type oauthClient struct {
	id     string
	secret string
}

func probeChallenge(ctx context.Context, endpoint string, client *http.Client) (ch *challengeInfo, asked bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return nil, false, fmt.Errorf("mcp: oauth probe: %w", err)
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("User-Agent", protocol.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("mcp: server %q: oauth probe: %w", endpoint, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		return nil, false, nil
	}
	ch = &challengeInfo{}
	asked = true
	for _, v := range resp.Header.Values("WWW-Authenticate") {
		ch.resourceMetadata = firstParam(v, "resource_metadata")
		if s := firstParam(v, "scope"); s != "" {
			ch.scope = s
		}
	}
	return ch, asked, nil
}

func firstParam(header, key string) string {
	for _, part := range strings.Split(header, ",") {
		k, val, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.EqualFold(k, key) {
			return strings.Trim(strings.TrimSpace(val), "\"")
		}
	}
	return ""
}

type authServerDoc struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	RegistrationEndpoint  string `json:"registration_endpoint"`
}

func discoverOAuth(ctx context.Context, cfg *config.MCPServer, ch *challengeInfo, redirectURI string, known oauthClient, client *http.Client) (*oauthMeta, error) {
	doc, err := authServerDocument(ctx, cfg, ch, client)
	if err != nil {
		return nil, err
	}
	if doc.AuthorizationEndpoint == "" {
		return nil, fmt.Errorf("mcp: oauth: discovery named no authorization endpoint")
	}
	meta := &oauthMeta{authorize: doc.AuthorizationEndpoint, token: doc.TokenEndpoint, registration: doc.RegistrationEndpoint, resource: cfg.URL}
	// A configured client is used as is: no registration, which is what a
	// server that does not support dynamic registration needs.
	if o := cfg.OAuthConfig; o != nil && o.ClientID != "" {
		meta.clientID, meta.clientSecret = o.ClientID, o.ClientSecret
		return meta, nil
	}
	// A client the tokens were already issued to is reused instead of
	// registering another one: the stored refresh token only works for the
	// client that requested it.
	if known.id != "" {
		meta.clientID, meta.clientSecret = known.id, known.secret
		return meta, nil
	}
	// Dynamic registration when the server offers it and the config allows it.
	if doc.RegistrationEndpoint != "" && allowsRegistration(cfg) {
		name := oauthClientName
		if o := cfg.OAuthConfig; o != nil && o.ClientName != "" {
			name = o.ClientName
		}
		id, secret, err := registerNamedClient(ctx, doc.RegistrationEndpoint, redirectURI, name, client)
		if err != nil {
			return nil, err
		}
		meta.clientID, meta.clientSecret = id, secret
	}
	return meta, nil
}

// authServerDocument finds the authorization server's document. A configured
// authServerMetadataUrl is trusted instead of discovery; otherwise the
// server's protected resource metadata names the issuer.
func authServerDocument(ctx context.Context, cfg *config.MCPServer, ch *challengeInfo, client *http.Client) (*authServerDoc, error) {
	if o := cfg.OAuthConfig; o != nil && o.AuthServerMetadataURL != "" {
		var doc authServerDoc
		if err := getJSON(ctx, o.AuthServerMetadataURL, client, &doc); err != nil {
			return nil, fmt.Errorf("mcp: oauth: auth server metadata: %w", err)
		}
		return &doc, nil
	}
	metaURL := ch.resourceMetadata
	if metaURL == "" {
		metaURL = protectedResourceURL(cfg.URL)
	}
	var resource struct {
		AuthorizationServers []string `json:"authorization_servers"`
		ScopesSupported      []string `json:"scopes_supported"`
	}
	if err := getJSON(ctx, metaURL, client, &resource); err != nil {
		return nil, fmt.Errorf("mcp: oauth: protected resource metadata: %w", err)
	}
	if len(resource.AuthorizationServers) == 0 {
		return nil, fmt.Errorf("mcp: oauth: metadata named no authorization server")
	}
	issuer := strings.TrimRight(resource.AuthorizationServers[0], "/")
	for _, suffix := range []string{"/.well-known/openid-configuration", "/.well-known/oauth-authorization-server"} {
		var doc authServerDoc
		if err := getJSON(ctx, issuer+suffix, client, &doc); err == nil && doc.AuthorizationEndpoint != "" {
			return &doc, nil
		}
	}
	return nil, fmt.Errorf("mcp: oauth: discovery named no authorization endpoint")
}

// allowsRegistration reports whether dynamic client registration may run. A
// configured cimd client and an explicit dcr mode both say no to registering.
func allowsRegistration(cfg *config.MCPServer) bool {
	o := cfg.OAuthConfig
	if o == nil {
		return true
	}
	return o.ClientRegistration != config.OAuthRegistrationCIMD
}

func registerNamedClient(ctx context.Context, endpoint, redirectURI, name string, client *http.Client) (id, secret string, err error) {
	body, _ := json.Marshal(map[string]any{
		"client_name": name, "redirect_uris": []string{redirectURI},
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
		"token_endpoint_auth_method": "none",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("mcp: oauth: register: %w", err)
	}
	defer resp.Body.Close()
	var out struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.ClientID == "" {
		return "", "", fmt.Errorf("mcp: oauth: registration failed")
	}
	return out.ClientID, out.ClientSecret, nil
}

func (m *oauthMeta) authorizeURL(clientID, redirectURI, challenge, state, scope string, cfg *config.MCPServer) string {
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	q.Set("resource", cfg.URL)
	if scope != "" {
		q.Set("scope", scope)
	}
	return m.authorize + "?" + q.Encode()
}

// oauthScopeFor resolves the scope one sign-in asks for. A configured scope
// replaces the advertised one; with neither, offline_access and openid are
// asked for, which is what keeps a refresh token available.
func oauthScopeFor(cfg *config.MCPServer, advertised string) string {
	if o := cfg.OAuthConfig; o != nil && o.Scope != "" {
		return o.Scope
	}
	if advertised != "" {
		return advertised
	}
	return "offline_access openid"
}

func exchangeCode(ctx context.Context, meta *oauthMeta, code, redirectURI, verifier string, client *http.Client) (config.Credential, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", verifier)
	form.Set("client_id", meta.clientID)
	if meta.resource != "" {
		form.Set("resource", meta.resource)
	}
	tok, err := postToken(ctx, meta.token, form, meta.clientID, meta.clientSecret, client)
	if err != nil {
		return config.Credential{}, err
	}
	return tok, nil
}

func postToken(ctx context.Context, endpoint string, form url.Values, clientID, secret string, client *http.Client) (config.Credential, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return config.Credential{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if secret != "" {
		req.SetBasicAuth(clientID, secret)
	}
	resp, err := client.Do(req)
	if err != nil {
		return config.Credential{}, fmt.Errorf("mcp: oauth: token: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var out struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		Error        string `json:"error"`
		Description  string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return config.Credential{}, tokenExchangeError(resp.StatusCode, out.Error, out.Description)
	}
	cred := config.Credential{Type: config.TypeOAuth, Access: out.AccessToken, Refresh: out.RefreshToken}
	if out.ExpiresIn > 0 {
		cred.Expires = time.Now().Add(time.Duration(out.ExpiresIn) * time.Second).Unix()
	}
	return cred, nil
}

// tokenExchangeError reports why the token endpoint refused, naming the
// provider's own error code instead of hiding it behind one generic message.
func tokenExchangeError(status int, code, description string) error {
	switch {
	case code != "" && description != "":
		return fmt.Errorf("mcp: oauth: token exchange failed: %s: %s (status %d)", code, description, status)
	case code != "":
		return fmt.Errorf("mcp: oauth: token exchange failed: %s (status %d)", code, status)
	default:
		return fmt.Errorf("mcp: oauth: token exchange failed (status %d)", status)
	}
}

func getJSON(ctx context.Context, rawURL string, client *http.Client, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}

func protectedResourceURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Path = "/.well-known/oauth-protected-resource" + strings.TrimSuffix(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// OpenBrowser opens url with the platform opener; best effort.
func OpenBrowser(rawURL string) {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		cmd, args = "open", []string{rawURL}
	case "windows":
		cmd, args = "rundll32", []string{"url.dll,FileProtocolHandler", rawURL}
	default:
		cmd, args = "xdg-open", []string{rawURL}
	}
	_ = exec.Command(cmd, args...).Start()
}

// DefaultPrompt builds the terminal prompt: show URL, open browser, await
// the loopback callback.
func DefaultPrompt() Prompt {
	var p Prompt
	p.ShowURL = func(u string) {
		fmt.Println("Open this URL to sign in:")
		fmt.Println(u)
		OpenBrowser(u)
	}
	p.Redirect = func(ctx context.Context, authURL string) (string, error) {
		l, err := ListenForRedirect()
		if err != nil {
			return "", err
		}
		p.RedirectURI = l.URL()
		_ = authURL
		return l.Await(ctx)
	}
	return p
}
