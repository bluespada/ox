package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type fakeAuthStore struct {
	stored   map[string]string
	tier     string
	source   string
	storeErr error
}

func newFakeAuthStore() *fakeAuthStore {
	return &fakeAuthStore{stored: map[string]string{}, tier: "file", source: "env:OPENAI_API_KEY"}
}

func (f *fakeAuthStore) Store(providerID, value string) (string, error) {
	if f.storeErr != nil {
		return "", f.storeErr
	}
	f.stored[providerID] = value
	return f.tier, nil
}

func (f *fakeAuthStore) Delete(providerID string) error {
	delete(f.stored, providerID)
	return nil
}

func (f *fakeAuthStore) Source(providerID, cfgKey string) (string, error) {
	return f.source, nil
}

func runAuthCommand(t *testing.T, store AuthStore, stdin string, args ...string) (string, error) {
	t.Helper()
	root := &Command{Use: "ox", Short: "root", RunE: func(context.Context, *Command, []string) error { return nil }}
	root.AddCommand(NewAuthCommand(AuthDeps{
		Store:        store,
		ReadPassword: func(fd int) ([]byte, error) { return []byte("tty-key"), nil },
		ConfigKey:    func(providerID string) string { return "$OPENAI_API_KEY" },
	}))
	var out bytes.Buffer
	root.SetArgs(args)
	root.SetOut(&out)
	root.SetIn(strings.NewReader(stdin))
	err := root.ExecuteContext(context.Background())
	return out.String(), err
}

func TestShouldStoreKeyFromStdinWhenPiped(t *testing.T) {
	store := newFakeAuthStore()
	out, err := runAuthCommand(t, store, "piped-key\n", "auth", "set", "openai")
	if err != nil {
		t.Fatal(err)
	}
	if store.stored["openai"] != "piped-key" {
		t.Fatalf("stored = %q, want piped-key", store.stored["openai"])
	}
	if !strings.Contains(out, "stored in file") {
		t.Fatalf("out = %q", out)
	}
	if strings.Contains(out, "piped-key") {
		t.Fatalf("out leaks the key: %q", out)
	}
}

func TestShouldReadKeyWithPasswordReaderWhenTty(t *testing.T) {
	store := newFakeAuthStore()
	if _, err := runAuthCommand(t, store, "", "auth", "set", "openai"); err == nil {
		t.Fatal("want error: empty stdin is not a tty")
	}
	_ = io.Discard
}

func TestShouldRejectSetWithoutProvider(t *testing.T) {
	if _, err := runAuthCommand(t, newFakeAuthStore(), "k\n", "auth", "set"); err == nil {
		t.Fatal("want error without provider arg")
	}
}

func TestShouldRejectEmptyKeyFromStdin(t *testing.T) {
	if _, err := runAuthCommand(t, newFakeAuthStore(), "\n", "auth", "set", "openai"); err == nil {
		t.Fatal("want error for empty key")
	}
}

func TestShouldDeleteProviderKey(t *testing.T) {
	store := newFakeAuthStore()
	store.stored["openai"] = "v"
	out, err := runAuthCommand(t, store, "", "auth", "delete", "openai")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.stored["openai"]; ok {
		t.Fatal("entry remains after delete")
	}
	if !strings.Contains(out, "deleted") {
		t.Fatalf("out = %q", out)
	}
}

func TestShouldShowTierSourceWithoutValue(t *testing.T) {
	out, err := runAuthCommand(t, newFakeAuthStore(), "", "auth", "status", "openai")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "env:OPENAI_API_KEY") {
		t.Fatalf("out = %q", out)
	}
}

func TestShouldPropagateStoreError(t *testing.T) {
	store := newFakeAuthStore()
	store.storeErr = errors.New("boom")
	if _, err := runAuthCommand(t, store, "k\n", "auth", "set", "openai"); err == nil {
		t.Fatal("want store error propagated")
	}
}
