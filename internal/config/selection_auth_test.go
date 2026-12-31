package config

import (
	"os"
	"testing"
)

type fakeCredentialResolver struct {
	value string
	err   error
}

func (f fakeCredentialResolver) Resolve(providerID, cfgKey string) (string, error) {
	return f.value, f.err
}

func TestShouldResolveKeyThroughResolverWhenPresent(t *testing.T) {
	sel := Selection{ProviderID: "openai", Provider: Provider{Key: "$OPENAI_API_KEY"}}
	got, err := sel.ClientConfigWith(fakeCredentialResolver{value: "ring-key"})
	if err != nil || got.APIKey != "ring-key" {
		t.Fatalf("APIKey = %q err=%v, want ring-key", got.APIKey, err)
	}
}

func TestShouldFallThroughToEnvWhenResolverReturnsEmpty(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "env-key")
	sel := Selection{ProviderID: "openai", Provider: Provider{Key: "$OPENAI_API_KEY"}}
	got, err := sel.ClientConfigWith(fakeCredentialResolver{})
	if err != nil || got.APIKey != "env-key" {
		t.Fatalf("APIKey = %q err=%v, want env-key", got.APIKey, err)
	}
}

func TestShouldFallThroughToLiteralWhenResolverReturnsEmpty(t *testing.T) {
	sel := Selection{ProviderID: "openai", Provider: Provider{Key: "literal-key"}}
	got, err := sel.ClientConfigWith(fakeCredentialResolver{})
	if err != nil || got.APIKey != "literal-key" {
		t.Fatalf("APIKey = %q err=%v, want literal-key", got.APIKey, err)
	}
}

func TestShouldFallThroughWhenConfiguredEnvUnset(t *testing.T) {
	os.Unsetenv("OPENAI_MISSING_XYZ")
	sel := Selection{ProviderID: "openai", Provider: Provider{Key: "$OPENAI_MISSING_XYZ"}}
	got, err := sel.ClientConfig()
	if err != nil || got.APIKey != "" {
		t.Fatalf("APIKey = %q err=%v, want empty without error (anonymous)", got.APIKey, err)
	}
}

func TestShouldAllowAnonymousProviderWhenKeyEmpty(t *testing.T) {
	sel := Selection{ProviderID: "local", Provider: Provider{Key: ""}}
	got, err := sel.ClientConfig()
	if err != nil || got.APIKey != "" {
		t.Fatalf("APIKey = %q err=%v, want empty without error", got.APIKey, err)
	}
}

func TestShouldStillRejectMissingHeaderEnv(t *testing.T) {
	os.Unsetenv("HEADER_MISSING_XYZ")
	sel := Selection{ProviderID: "openai", Provider: Provider{Headers: map[string]string{"X-Key": "$HEADER_MISSING_XYZ"}}}
	if _, err := sel.ClientConfig(); err == nil {
		t.Fatal("want error for unset header env var")
	}
}
