package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Credential types stored in auth.json.
const (
	TypeAPIKey = "api_key"
	TypeOAuth  = "oauth"
)

// Credential is one entry of ~/.ox/auth.json, keyed by provider id.
// OAuth carries access, refresh, and expiry; api_key carries Key only.
type Credential struct {
	Type    string `json:"type"`
	Key     string `json:"key,omitempty"`
	Access  string `json:"access,omitempty"`
	Refresh string `json:"refresh,omitempty"`
	Expires int64  `json:"expires,omitempty"`
	// ClientID and ClientSecret are the OAuth client the tokens were issued
	// to. A refresh token is bound to that client, so a refresh must send the
	// same client_id rather than register a new client.
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
	Provider     string `json:"-"`
	Source       string `json:"-"`
}

// CredentialResolver resolves a provider credential. internal/auth
// implements it; config declares it so selection stays free of the
// keyring implementation.
type CredentialResolver interface {
	Resolve(providerID string, cfgKey string) (string, error)
}

// readAuthFile reads the whole auth.json. A missing file reports
// absence, not an error.
func readAuthFile(path string) (all map[string]Credential, exists bool, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("config: read %s: %w", path, err)
	}
	if len(raw) == 0 {
		return map[string]Credential{}, true, nil
	}
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, false, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if all == nil {
		all = map[string]Credential{}
	}
	return all, true, nil
}

// CredentialFromFile reads one validated entry from auth.json.
func CredentialFromFile(path, providerID string) (Credential, bool, error) {
	if providerID == "" {
		return Credential{}, false, fmt.Errorf("config: empty provider id")
	}
	all, _, err := readAuthFile(path)
	if err != nil {
		return Credential{}, false, err
	}
	if all == nil {
		return Credential{}, false, nil
	}
	c, ok := all[providerID]
	if !ok {
		return Credential{}, false, nil
	}
	switch c.Type {
	case TypeAPIKey:
		if c.Key == "" {
			return Credential{}, false, fmt.Errorf("%w: provider %q auth file tier: empty api_key", ErrInvalidCredentials, providerID)
		}
	case TypeOAuth:
		if c.Access == "" {
			return Credential{}, false, fmt.Errorf("%w: provider %q auth file tier: empty oauth access", ErrInvalidCredentials, providerID)
		}
	default:
		return Credential{}, false, fmt.Errorf("%w: provider %q auth file tier: unknown type %q", ErrInvalidCredentials, providerID, c.Type)
	}
	c.Provider = providerID
	c.Source = "file"
	return c, true, nil
}

// SaveCredentialToFile writes one api_key entry, preserving the rest.
func SaveCredentialToFile(path, providerID, value string) error {
	if providerID == "" {
		return fmt.Errorf("config: empty provider id")
	}
	if value == "" {
		return fmt.Errorf("%w: provider %q empty credential value", ErrInvalidCredentials, providerID)
	}
	all, _, err := readAuthFile(path)
	if err != nil {
		return err
	}
	if all == nil {
		all = map[string]Credential{}
	}
	all[providerID] = Credential{Type: TypeAPIKey, Key: value}
	return writeCredentials(path, all)
}

// DeleteCredentialFromFile removes one entry. Absence is not an error.
func DeleteCredentialFromFile(path, providerID string) error {
	if providerID == "" {
		return fmt.Errorf("config: empty provider id")
	}
	all, exists, err := readAuthFile(path)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if _, ok := all[providerID]; !ok {
		return nil
	}
	delete(all, providerID)
	return writeCredentials(path, all)
}

// SaveCredential writes one full entry (api_key or oauth), preserving the
// rest of the file. Validation matches CredentialFromFile.
func SaveCredential(path, providerID string, cred *Credential) error {
	if providerID == "" {
		return fmt.Errorf("config: empty provider id")
	}
	switch cred.Type {
	case TypeAPIKey:
		if cred.Key == "" {
			return fmt.Errorf("%w: provider %q empty api_key", ErrInvalidCredentials, providerID)
		}
	case TypeOAuth:
		if cred.Access == "" {
			return fmt.Errorf("%w: provider %q empty oauth access", ErrInvalidCredentials, providerID)
		}
	default:
		return fmt.Errorf("%w: provider %q unknown type %q", ErrInvalidCredentials, providerID, cred.Type)
	}
	all, _, err := readAuthFile(path)
	if err != nil {
		return err
	}
	if all == nil {
		all = map[string]Credential{}
	}
	cred.Provider = ""
	cred.Source = ""
	all[providerID] = *cred
	return writeCredentials(path, all)
}

func writeCredentials(path string, all map[string]Credential) error {
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode %s: %w", path, err)
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	return nil
}
