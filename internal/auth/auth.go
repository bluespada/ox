// Package auth resolves provider credentials in three tiers: OS
// keyring first, the provider configured key (env var or literal)
// second, ~/.ox/auth.json third. Ported from zeta internal/auth.
package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/zalando/go-keyring"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/util/resolve"
)

// Service is the keyring service name. The user is the provider id.
const Service = "ox"

// Backend abstracts the OS keyring so tests can stub it. A backend
// must return rather than wait: Resolve reads any failure as absence.
type Backend interface {
	Get(service, user string) (string, error)
	Set(service, user, password string) error
	Delete(service, user string) error
}

// Resolver resolves provider credentials across the three tiers.
type Resolver struct {
	backend  Backend
	authPath string
}

var _ config.CredentialResolver = (*Resolver)(nil)

// NewResolver builds a Resolver on the given backend and auth.json
// path. A nil backend selects the production OS keyring.
func NewResolver(backend Backend, authPath string) *Resolver {
	if backend == nil {
		backend = DefaultBackend()
	}
	return &Resolver{backend: backend, authPath: authPath}
}

// DefaultResolver builds a Resolver on the production keyring and
// the default ~/.ox/auth.json path.
func DefaultResolver() *Resolver {
	path := ""
	if r, err := resolve.Default(); err == nil {
		path = r.AuthFile()
	}
	return NewResolver(nil, path)
}

// Resolve returns the credential for providerID: keyring first, then
// the configured key (a $VAR env lookup or a literal), then the auth
// file. Any keyring failure falls through silently, and a provider
// with no credential in any tier resolves to an empty key without
// error, so anonymous local endpoints keep working. A malformed auth
// file is an error. Errors never carry the credential value.
// It satisfies config.CredentialResolver.
func (r *Resolver) Resolve(providerID, cfgKey string) (string, error) {
	v, _, err := r.resolve(providerID, cfgKey)
	return v, err
}

// Source reports which tier wins for providerID (keyring, env:NAME,
// config, or file), or an empty string when no tier holds a credential.
func (r *Resolver) Source(providerID, cfgKey string) (string, error) {
	_, src, err := r.resolve(providerID, cfgKey)
	return src, err
}

func (r *Resolver) resolve(providerID, cfgKey string) (value, source string, err error) {
	if providerID == "" {
		return "", "", fmt.Errorf("auth: empty provider id")
	}
	if v, err := r.backend.Get(Service, providerID); err == nil && v != "" {
		return v, "keyring", nil
	}
	if v, src := envTier(cfgKey); v != "" {
		return v, src, nil
	}
	cred, ok, err := config.CredentialFromFile(r.authPath, providerID)
	if err != nil {
		return "", "", err
	}
	if ok {
		if cred.Type == config.TypeOAuth {
			return cred.Access, "file", nil
		}
		return cred.Key, "file", nil
	}
	return "", "", nil
}

// ResolveCredential returns the full credential for providerID across the
// tiers. A keyring hit is an api_key (or JSON-encoded oauth from
// SaveCredential); env/config wins next; the file tier last. Absence is
// (zero, false, nil), never an error.
func (r *Resolver) ResolveCredential(providerID, cfgKey string) (config.Credential, bool, error) {
	if providerID == "" {
		return config.Credential{}, false, fmt.Errorf("auth: empty provider id")
	}
	if v, err := r.backend.Get(Service, providerID); err == nil && v != "" {
		if cred, ok := decodeStored(v); ok {
			cred.Provider = providerID
			cred.Source = "keyring"
			return cred, true, nil
		}
		return config.Credential{Type: config.TypeAPIKey, Key: v, Provider: providerID, Source: "keyring"}, true, nil
	}
	if v, src := envTier(cfgKey); v != "" {
		return config.Credential{Type: config.TypeAPIKey, Key: v, Provider: providerID, Source: src}, true, nil
	}
	cred, ok, err := config.CredentialFromFile(r.authPath, providerID)
	if err != nil {
		return config.Credential{}, false, err
	}
	if !ok {
		return config.Credential{}, false, nil
	}
	return cred, true, nil
}

// SaveCredential stores a full credential, preferring the keyring. An
// api_key stores raw (same as Store); oauth stores a JSON blob the
// keyring holds opaquely. Falls back to the file tier.
func (r *Resolver) SaveCredential(providerID string, cred *config.Credential) error {
	if providerID == "" {
		return fmt.Errorf("auth: empty provider id")
	}
	value := encodeStored(cred)
	if value == "" {
		return fmt.Errorf("auth: provider %q empty credential value", providerID)
	}
	if err := r.backend.Set(Service, providerID, value); err == nil {
		return nil
	}
	return config.SaveCredential(r.authPath, providerID, cred)
}

func encodeStored(cred *config.Credential) string {
	if cred.Type == config.TypeOAuth {
		data, err := json.Marshal(cred)
		if err != nil {
			return cred.Access
		}
		return string(data)
	}
	return cred.Key
}

func decodeStored(v string) (config.Credential, bool) {
	var cred config.Credential
	if json.Unmarshal([]byte(v), &cred) != nil {
		return config.Credential{}, false
	}
	if cred.Type != config.TypeOAuth || cred.Access == "" {
		return config.Credential{}, false
	}
	return cred, true
}

// envTier resolves the configured key: $VAR names an env var, any
// other non-empty value is used literally.
func envTier(cfgKey string) (value, source string) {
	if cfgKey == "" {
		return "", ""
	}
	if strings.HasPrefix(cfgKey, "$") {
		name := cfgKey[1:]
		if v, ok := os.LookupEnv(name); ok && v != "" {
			return v, "env:" + name
		}
		return "", ""
	}
	return cfgKey, "config"
}

// Store saves a credential, preferring the keyring and falling back
// to auth.json when the keyring cannot store. It reports the tier
// that took the value: keyring or file.
func (r *Resolver) Store(providerID, value string) (string, error) {
	if providerID == "" {
		return "", fmt.Errorf("auth: empty provider id")
	}
	if value == "" {
		return "", fmt.Errorf("auth: provider %q empty credential value", providerID)
	}
	if err := r.backend.Set(Service, providerID, value); err == nil {
		return "keyring", nil
	} else if ferr := config.SaveCredentialToFile(r.authPath, providerID, value); ferr != nil {
		return "", fmt.Errorf("auth: provider %q keyring store: %w; file store: %w", providerID, classifyKeyringErr(err), ferr)
	}
	return "file", nil
}

// Delete removes the credential from both stores. A missing entry in
// either store is not an error.
func (r *Resolver) Delete(providerID string) error {
	if providerID == "" {
		return fmt.Errorf("auth: empty provider id")
	}
	ringErr := r.backend.Delete(Service, providerID)
	if errors.Is(ringErr, keyring.ErrNotFound) {
		ringErr = nil
	}
	return errors.Join(ringErr, config.DeleteCredentialFromFile(r.authPath, providerID))
}
