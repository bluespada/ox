package tui

import (
	"context"
	"errors"
	"os"
	"testing"
)

// fakeClipboard is one backend with fixed answers, so the fallback order is
// tested without a display server.
type fakeClipboard struct {
	types   []string
	data    []byte
	listErr error
	readErr error
	readAs  *string
}

func (f *fakeClipboard) list(context.Context) ([]string, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.types, nil
}

func (f *fakeClipboard) read(_ context.Context, mediaType string) ([]byte, error) {
	if f.readAs != nil {
		*f.readAs = mediaType
	}
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.data, nil
}

func TestShouldPickThePreferredImageTypeOffered(t *testing.T) {
	cases := []struct {
		name  string
		types []string
		want  string
		ok    bool
	}{
		{"png beats jpeg", []string{"image/jpeg", "image/png"}, "image/png", true},
		{"text is ignored", []string{"text/plain;charset=utf-8", "UTF8_STRING"}, "", false},
		{"type parameters are stripped", []string{"image/png;bit_depth=8"}, "image/png", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := preferredImageType(tc.types)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("preferredImageType(%v) = (%q, %v), want (%q, %v)", tc.types, got, ok, tc.want, tc.ok)
			}
		})
	}
}

// The first backend with a picture wins, and a backend that fails to list or
// read falls through to the next one.
func TestShouldFallThroughToTheNextClipboardBackend(t *testing.T) {
	var readType string
	backends := []clipboardBackend{
		&fakeClipboard{listErr: errors.New("wl-paste: not found")},
		&fakeClipboard{types: []string{"text/plain"}},
		&fakeClipboard{types: []string{"image/png"}, readErr: errors.New("xclip: empty")},
		&fakeClipboard{types: []string{"image/jpeg", "image/png"}, data: []byte("png-bytes"), readAs: &readType},
	}
	data, mediaType, err := readClipboardImage(context.Background(), backends)
	if err != nil {
		t.Fatalf("readClipboardImage error = %v, want the last backend to answer", err)
	}
	if string(data) != "png-bytes" || mediaType != "image/png" {
		t.Fatalf("read = (%q, %q), want the last backend bytes and type", data, mediaType)
	}
	if readType != "image/png" {
		t.Fatalf("read called with %q, want the preferred image type", readType)
	}
}

func TestShouldReportNoImageWhenNoBackendHasOne(t *testing.T) {
	backends := []clipboardBackend{
		&fakeClipboard{types: []string{"text/plain"}},
	}
	if _, _, err := readClipboardImage(context.Background(), backends); err == nil {
		t.Fatal("readClipboardImage error = nil, want a no-image error")
	}
}

// A clipboard picture is stored in a temporary file and the path inserted, so
// the agent reads the image by path.
func TestShouldWriteAClipboardImageToATemporaryFile(t *testing.T) {
	path, err := writeClipboardImage([]byte("png-bytes"), "image/jpeg")
	if err != nil {
		t.Fatalf("writeClipboardImage error = %v", err)
	}
	t.Cleanup(func() { os.Remove(path) })
	if got := path[len(path)-4:]; got != ".jpg" {
		t.Fatalf("path = %q, want a .jpg suffix for image/jpeg", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", path, err)
	}
	if string(data) != "png-bytes" {
		t.Fatalf("file = %q, want the clipboard bytes", data)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat(%s) error = %v", path, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mode = %o, want 0600 so other users cannot read the image", perm)
	}
}

func TestShouldReturnTheExtensionForAnImageType(t *testing.T) {
	cases := map[string]string{
		"image/png":       ".png",
		"image/jpeg":      ".jpg",
		"image/jpeg;x=1":  ".jpg",
		"image/webp":      ".webp",
		"image/gif":       ".gif",
		"application/pdf": ".png",
	}
	for mediaType, want := range cases {
		if got := extensionForMime(mediaType); got != want {
			t.Errorf("extensionForMime(%q) = %q, want %q", mediaType, got, want)
		}
	}
}
