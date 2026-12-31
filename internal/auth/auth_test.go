package auth_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/bluespada/ox/internal/auth"
	"github.com/bluespada/ox/internal/config"
)

type fakeBackend struct {
	values map[string]string
	getErr map[string]error
	setErr error
}

func newFake() *fakeBackend {
	return &fakeBackend{values: map[string]string{}, getErr: map[string]error{}}
}

func (f *fakeBackend) Get(_, user string) (string, error) {
	if err, ok := f.getErr[user]; ok {
		return "", err
	}
	v, ok := f.values[user]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (f *fakeBackend) Set(_, user, password string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.values[user] = password
	return nil
}

func (f *fakeBackend) Delete(_, user string) error {
	delete(f.values, user)
	return nil
}

func TestShouldPreferKeyringOverEnvAndFileWhenAllPresent(t *testing.T) {
	home := t.TempDir()
	authPath := filepath.Join(home, ".ox", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, []byte(`{"openai": {"type": "api_key", "key": "file-key"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_API_KEY", "env-key")
	fb := newFake()
	fb.values["openai"] = "ring-key"
	r := auth.NewResolver(fb, authPath)
	got, err := r.Resolve("openai", "$OPENAI_API_KEY")
	if err != nil {
		t.Fatal(err)
	}
	if got != "ring-key" {
		t.Fatalf("Resolve = %q, want ring-key", got)
	}
}

func TestShouldFallThroughToEnvWhenKeyringEmpty(t *testing.T) {
	r := auth.NewResolver(newFake(), filepath.Join(t.TempDir(), "auth.json"))
	t.Setenv("OPENAI_API_KEY", "env-key")
	got, err := r.Resolve("openai", "$OPENAI_API_KEY")
	if err != nil || got != "env-key" {
		t.Fatalf("Resolve = %q err=%v, want env-key", got, err)
	}
}

func TestShouldFallThroughToLiteralKeyWhenKeyringAndEnvMiss(t *testing.T) {
	r := auth.NewResolver(newFake(), filepath.Join(t.TempDir(), "auth.json"))
	got, err := r.Resolve("openai", "literal-key")
	if err != nil || got != "literal-key" {
		t.Fatalf("Resolve = %q err=%v, want literal-key", got, err)
	}
}

func TestShouldFallThroughToFileWhenKeyringAndEnvMiss(t *testing.T) {
	authPath := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(authPath, []byte(`{"openai": {"type": "api_key", "key": "file-key"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := auth.NewResolver(newFake(), authPath)
	got, err := r.Resolve("openai", "$OPENAI_MISSING_XYZ")
	if err != nil || got != "file-key" {
		t.Fatalf("Resolve = %q err=%v, want file-key", got, err)
	}
}

func TestShouldFallThroughToEnvWhenKeyringDaemonFails(t *testing.T) {
	fb := newFake()
	fb.getErr["openai"] = errors.New("dbus: no daemon")
	r := auth.NewResolver(fb, filepath.Join(t.TempDir(), "auth.json"))
	t.Setenv("OPENAI_API_KEY", "env-key")
	got, err := r.Resolve("openai", "$OPENAI_API_KEY")
	if err != nil || got != "env-key" {
		t.Fatalf("Resolve = %q err=%v, want env-key", got, err)
	}
}

func TestShouldReturnEmptyWhenNoTierHasCredential(t *testing.T) {
	r := auth.NewResolver(newFake(), filepath.Join(t.TempDir(), "auth.json"))
	got, err := r.Resolve("openai", "$OPENAI_MISSING_XYZ")
	if err != nil || got != "" {
		t.Fatalf("Resolve = %q err=%v, want empty without error (anonymous provider)", got, err)
	}
}

func TestShouldSurfaceMalformedAuthFile(t *testing.T) {
	authPath := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(authPath, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := auth.NewResolver(newFake(), authPath)
	if _, err := r.Resolve("openai", "$OPENAI_MISSING_XYZ"); err == nil {
		t.Fatal("want error for malformed auth file")
	}
}

func TestShouldStorePreferringKeyringWhenItAnswers(t *testing.T) {
	authPath := filepath.Join(t.TempDir(), "auth.json")
	fb := newFake()
	r := auth.NewResolver(fb, authPath)
	if _, err := r.Store("openai", "v"); err != nil {
		t.Fatal(err)
	}
	if fb.values["openai"] != "v" {
		t.Fatalf("keyring = %q, want v", fb.values["openai"])
	}
	if _, ok, _ := config.CredentialFromFile(authPath, "openai"); ok {
		t.Fatal("file tier must stay empty when keyring stores")
	}
}

func TestShouldStoreToFileWhenKeyringUnavailable(t *testing.T) {
	authPath := filepath.Join(t.TempDir(), "auth.json")
	fb := newFake()
	fb.setErr = errors.New("dbus: no daemon")
	r := auth.NewResolver(fb, authPath)
	if _, err := r.Store("openai", "v"); err != nil {
		t.Fatal(err)
	}
	cred, ok, err := config.CredentialFromFile(authPath, "openai")
	if err != nil || !ok || cred.Key != "v" {
		t.Fatalf("file cred = %+v ok=%v err=%v", cred, ok, err)
	}
}

func TestShouldDeleteFromBothStores(t *testing.T) {
	authPath := filepath.Join(t.TempDir(), "auth.json")
	fb := newFake()
	r := auth.NewResolver(fb, authPath)
	if _, err := r.Store("openai", "ring"); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveCredentialToFile(authPath, "openai", "file"); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete("openai"); err != nil {
		t.Fatal(err)
	}
	if _, ok := fb.values["openai"]; ok {
		t.Fatal("keyring entry remains")
	}
	if _, ok, _ := config.CredentialFromFile(authPath, "openai"); ok {
		t.Fatal("file entry remains")
	}
	if err := r.Delete("missing"); err != nil {
		t.Fatalf("delete missing = %v, want nil", err)
	}
}

func TestShouldReportSourceAndNeverValue(t *testing.T) {
	fb := newFake()
	fb.values["openai"] = "ring-key"
	r := auth.NewResolver(fb, filepath.Join(t.TempDir(), "auth.json"))
	src, err := r.Source("openai", "$OPENAI_API_KEY")
	if err != nil || src != "keyring" {
		t.Fatalf("Source = %q err=%v, want keyring", src, err)
	}
	src, err = r.Source("nobody", "")
	if err != nil || src != "" {
		t.Fatalf("Source(missing) = %q err=%v, want empty", src, err)
	}
}
