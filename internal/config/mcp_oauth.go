package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// OAuth client registration modes. auto and dcr register the client
// dynamically; cimd is a Client ID Metadata Document, which ox does not
// publish, so validation rejects it until it has one.
const (
	OAuthRegistrationAuto = "auto"
	OAuthRegistrationDCR  = "dcr"
	OAuthRegistrationCIMD = "cimd"
)

// MCPOAuth is the oauth object of one mcp.json entry: a pre-registered
// client, or the knobs of the dynamically registered one.
type MCPOAuth struct {
	ClientID              string
	ClientSecret          string
	CallbackPort          int
	CallbackURL           string
	Scope                 string
	ClientName            string
	ClientRegistration    string
	AuthServerMetadataURL string
}

type rawMCPOAuth struct {
	ClientID              string `json:"clientId"`
	ClientSecret          string `json:"clientSecret"`
	CallbackPort          int    `json:"callbackPort"`
	CallbackURL           string `json:"callbackUrl"`
	Scope                 string `json:"scope"`
	ClientName            string `json:"clientName"`
	ClientRegistration    string `json:"clientRegistration"`
	AuthServerMetadataURL string `json:"authServerMetadataUrl"`
}

// parseMCPOAuth reads the oauth field: absent and true leave OAuth on with no
// options, false turns it off, and an object turns it on with those options.
func parseMCPOAuth(raw json.RawMessage) (enabled bool, cfg *MCPOAuth, err error) {
	if len(raw) == 0 || string(raw) == "null" {
		return true, nil, nil
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b, nil, nil
	}
	var decl rawMCPOAuth
	if err := json.Unmarshal(raw, &decl); err != nil {
		return true, nil, fmt.Errorf("oauth: want a boolean or an object")
	}
	registration := strings.TrimSpace(decl.ClientRegistration)
	if registration == "" {
		registration = OAuthRegistrationAuto
	}
	return true, &MCPOAuth{
		ClientID:              strings.TrimSpace(decl.ClientID),
		ClientSecret:          strings.TrimSpace(decl.ClientSecret),
		CallbackPort:          decl.CallbackPort,
		CallbackURL:           strings.TrimSpace(decl.CallbackURL),
		Scope:                 strings.TrimSpace(decl.Scope),
		ClientName:            strings.TrimSpace(decl.ClientName),
		ClientRegistration:    strings.ToLower(registration),
		AuthServerMetadataURL: strings.TrimSpace(decl.AuthServerMetadataURL),
	}, nil
}

// validateMCPOAuth rejects options the flow cannot honour. It only checks the
// parts that would otherwise fail at sign-in time.
func validateMCPOAuth(o *MCPOAuth) error {
	if o == nil {
		return nil
	}
	switch o.ClientRegistration {
	case OAuthRegistrationAuto, OAuthRegistrationDCR:
	case OAuthRegistrationCIMD:
		if o.ClientID != "" || o.ClientName != "" {
			return fmt.Errorf("oauth: clientRegistration cimd cannot be combined with clientId or clientName")
		}
		if o.CallbackURL == "" || !isLoopbackCallback(o.CallbackURL) {
			return fmt.Errorf("oauth: clientRegistration cimd needs callbackUrl on localhost or 127.0.0.1 with path /callback")
		}
	default:
		return fmt.Errorf("oauth: clientRegistration %q: use auto, dcr, or cimd", o.ClientRegistration)
	}
	if o.CallbackURL != "" {
		u, err := url.Parse(o.CallbackURL)
		if err != nil || u.Scheme != "http" || !isLoopbackHost(u.Hostname()) {
			return fmt.Errorf("oauth: callbackUrl %q: want http on localhost, 127.0.0.1, or [::1]", o.CallbackURL)
		}
	}
	if o.CallbackPort < 0 || o.CallbackPort > 65535 {
		return fmt.Errorf("oauth: callbackPort %d: want a port in 1..65535", o.CallbackPort)
	}
	if o.AuthServerMetadataURL != "" && !isSecureOrLoopback(o.AuthServerMetadataURL) {
		return fmt.Errorf("oauth: authServerMetadataUrl %q: want https, or http on localhost", o.AuthServerMetadataURL)
	}
	return nil
}

// isLoopbackCallback reports whether raw is http on a loopback host with path
// /callback, the redirect a Client ID Metadata Document is registered for.
func isLoopbackCallback(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Path != "/callback" {
		return false
	}
	return isLoopbackHost(u.Hostname())
}

func isLoopbackHost(host string) bool {
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// isSecureOrLoopback reports whether raw is https, or http on a loopback host.
func isSecureOrLoopback(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	return u.Scheme == "http" && isLoopbackHost(u.Hostname())
}
