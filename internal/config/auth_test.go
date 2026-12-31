package config

import (
	"os"
	"testing"
)

func writeAuthFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestShouldLoadCredentialFromAuthFileWhenPresent(t *testing.T) {
	path := t.TempDir() + "/auth.json"
	writeAuthFile(t, path, "{\"openai\": {\"type\": \"api_key\", \"key\": \"file-key\"}}")
	got, ok, err := CredentialFromFile(path, "openai")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || got.Type != "api_key" || got.Key != "file-key" || got.Provider != "openai" {
		t.Fatalf("credential = %+v ok=%v", got, ok)
	}
}

func TestShouldReportAbsenceWhenAuthFileMissing(t *testing.T) {
	_, ok, err := CredentialFromFile(t.TempDir()+"/auth.json", "openai")
	if err != nil || ok {
		t.Fatalf("ok=%v err=%v, want absence without error", ok, err)
	}
}

func TestShouldReportAbsenceWhenProviderMissingFromAuthFile(t *testing.T) {
	path := t.TempDir() + "/auth.json"
	writeAuthFile(t, path, "{\"other\": {\"type\": \"api_key\", \"key\": \"x\"}}")
	_, ok, err := CredentialFromFile(path, "openai")
	if err != nil || ok {
		t.Fatalf("ok=%v err=%v, want absence without error", ok, err)
	}
}

func TestShouldLoadOAuthCredentialWhenAccessPresent(t *testing.T) {
	path := t.TempDir() + "/auth.json"
	writeAuthFile(t, path, "{\"anthropic\": {\"type\": \"oauth\", \"access\": \"a\", \"refresh\": \"r\", \"expires\": 99}}")
	got, ok, err := CredentialFromFile(path, "anthropic")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || got.Type != "oauth" || got.Access != "a" || got.Refresh != "r" || got.Expires != 99 {
		t.Fatalf("credential = %+v ok=%v", got, ok)
	}
}

func TestShouldRefuseUnknownCredentialType(t *testing.T) {
	path := t.TempDir() + "/auth.json"
	writeAuthFile(t, path, "{\"openai\": {\"type\": \"oauth_key\", \"key\": \"x\"}}")
	if _, _, err := CredentialFromFile(path, "openai"); err == nil {
		t.Fatal("want error for unknown type")
	}
}

func TestShouldRefuseEmptyAPIKey(t *testing.T) {
	path := t.TempDir() + "/auth.json"
	writeAuthFile(t, path, "{\"openai\": {\"type\": \"api_key\"}}")
	if _, _, err := CredentialFromFile(path, "openai"); err == nil {
		t.Fatal("want error for empty api_key")
	}
}

func TestShouldRefuseEmptyOAuthAccess(t *testing.T) {
	path := t.TempDir() + "/auth.json"
	writeAuthFile(t, path, "{\"openai\": {\"type\": \"oauth\", \"refresh\": \"r\"}}")
	if _, _, err := CredentialFromFile(path, "openai"); err == nil {
		t.Fatal("want error for empty oauth access")
	}
}

func TestShouldRefuseMalformedAuthFile(t *testing.T) {
	path := t.TempDir() + "/auth.json"
	writeAuthFile(t, path, "{not json")
	if _, _, err := CredentialFromFile(path, "openai"); err == nil {
		t.Fatal("want error for malformed file")
	}
}

func TestShouldRoundTripCredentialThroughSaveAndDelete(t *testing.T) {
	path := t.TempDir() + "/auth.json"
	if err := SaveCredentialToFile(path, "openai", "saved-key"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
	}
	got, ok, err := CredentialFromFile(path, "openai")
	if err != nil || !ok || got.Key != "saved-key" {
		t.Fatalf("credential = %+v ok=%v err=%v", got, ok, err)
	}
	if err := DeleteCredentialFromFile(path, "openai"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := CredentialFromFile(path, "openai"); err != nil || ok {
		t.Fatalf("after delete ok=%v err=%v", ok, err)
	}
	if err := DeleteCredentialFromFile(path, "openai"); err != nil {
		t.Fatalf("second delete = %v, want nil", err)
	}
}

func TestShouldPreserveOtherProvidersWhenSaving(t *testing.T) {
	path := t.TempDir() + "/auth.json"
	if err := SaveCredentialToFile(path, "openai", "k1"); err != nil {
		t.Fatal(err)
	}
	if err := SaveCredentialToFile(path, "anthropic", "k2"); err != nil {
		t.Fatal(err)
	}
	a, _, _ := CredentialFromFile(path, "openai")
	b, _, _ := CredentialFromFile(path, "anthropic")
	if a.Key != "k1" || b.Key != "k2" {
		t.Fatalf("openai=%q anthropic=%q", a.Key, b.Key)
	}
}
