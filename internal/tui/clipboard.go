package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// clipboardTimeout bounds one clipboard tool call. A tool waiting on a
// clipboard owner that never answers must not stall the paste.
const clipboardTimeout = 2 * time.Second

// clipboardImageTypes are the media types pasted as an image attachment, in
// preference order: a clipboard offering both text and a picture pastes the
// picture.
var clipboardImageTypes = []string{"image/png", "image/jpeg", "image/webp", "image/gif"}

// clipboardBackend reads image types from the system clipboard.
type clipboardBackend interface {
	// list reports the media types the clipboard offers.
	list(ctx context.Context) ([]string, error)
	// read returns the bytes of one media type.
	read(ctx context.Context, mediaType string) ([]byte, error)
}

// clipboardBackends returns the backends to try in order for this session: the
// tool for the display server in use, and the Windows clipboard through
// powershell.exe on WSL, where a Windows screenshot is invisible to the Linux
// clipboard.
func clipboardBackends() []clipboardBackend {
	if runtime.GOOS == "darwin" {
		return []clipboardBackend{osascriptClipboard{}}
	}
	var backends []clipboardBackend
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		backends = append(backends, wlPasteClipboard{})
	}
	if os.Getenv("DISPLAY") != "" {
		backends = append(backends, xclipClipboard{})
	}
	if isWSL() {
		backends = append(backends, powershellClipboard{})
	}
	return backends
}

// isWSL reports whether a Linux session runs under Windows WSL.
func isWSL() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	return os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != ""
}

// runClipboardTool runs one clipboard tool under the clipboard timeout and
// returns its stdout. An absent or failing tool returns an error so the next
// backend runs.
func runClipboardTool(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, clipboardTimeout)
	defer cancel()
	var stdout bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return stdout.Bytes(), nil
}

type wlPasteClipboard struct{}

func (wlPasteClipboard) list(ctx context.Context) ([]string, error) {
	out, err := runClipboardTool(ctx, "wl-paste", "--list-types")
	if err != nil {
		return nil, err
	}
	return splitLines(out), nil
}

func (wlPasteClipboard) read(ctx context.Context, mediaType string) ([]byte, error) {
	return runClipboardTool(ctx, "wl-paste", "--no-newline", "--type", mediaType)
}

type xclipClipboard struct{}

func (xclipClipboard) list(ctx context.Context) ([]string, error) {
	out, err := runClipboardTool(ctx, "xclip", "-selection", "clipboard", "-t", "TARGETS", "-o")
	if err != nil {
		return nil, err
	}
	return splitLines(out), nil
}

func (xclipClipboard) read(ctx context.Context, mediaType string) ([]byte, error) {
	return runClipboardTool(ctx, "xclip", "-selection", "clipboard", "-t", mediaType, "-o")
}

// osascriptClipboard reads a macOS clipboard picture as PNG through the
// AppleScript clipboard coercion, so no cgo or Cocoa binding is needed.
type osascriptClipboard struct{}

func (osascriptClipboard) list(context.Context) ([]string, error) {
	return []string{"image/png"}, nil
}

func (osascriptClipboard) read(ctx context.Context, _ string) ([]byte, error) {
	return runClipboardTool(ctx, "osascript", "-e",
		"set the clipboard to (the clipboard as «class PNGf»)")
}

// powershellClipboard reads a Windows clipboard bitmap through WinForms and
// prints it as base64 PNG.
type powershellClipboard struct{}

// powershellImageScript prints the Windows clipboard bitmap as base64 PNG, or
// nothing when the clipboard holds no picture.
const powershellImageScript = "Add-Type -AssemblyName System.Windows.Forms; " +
	"Add-Type -AssemblyName System.Drawing; " +
	"$image = [System.Windows.Forms.Clipboard]::GetImage(); " +
	"if ($image) { " +
	"$stream = New-Object System.IO.MemoryStream; " +
	"$image.Save($stream, [System.Drawing.Imaging.ImageFormat]::Png); " +
	"[Convert]::ToBase64String($stream.ToArray()) }"

func (powershellClipboard) list(ctx context.Context) ([]string, error) {
	out, err := runClipboardTool(ctx, "powershell.exe", "-NoProfile", "-Command", powershellImageScript)
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(out))) == 0 {
		return nil, nil
	}
	return []string{"image/png"}, nil
}

func (powershellClipboard) read(ctx context.Context, _ string) ([]byte, error) {
	out, err := runClipboardTool(ctx, "powershell.exe", "-NoProfile", "-Command", powershellImageScript)
	if err != nil {
		return nil, err
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	if err != nil {
		return nil, fmt.Errorf("powershell: decode image: %w", err)
	}
	return decoded, nil
}

func splitLines(out []byte) []string {
	var lines []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// preferredImageType picks the first supported image type the clipboard offers.
func preferredImageType(types []string) (string, bool) {
	for _, want := range clipboardImageTypes {
		for _, offered := range types {
			if strings.EqualFold(baseMimeType(offered), want) {
				return want, true
			}
		}
	}
	return "", false
}

// baseMimeType strips parameters such as a charset from a media type.
func baseMimeType(mediaType string) string {
	base, _, _ := strings.Cut(mediaType, ";")
	return strings.ToLower(strings.TrimSpace(base))
}

// extensionForMime returns the file extension for an image media type.
func extensionForMime(mediaType string) string {
	switch baseMimeType(mediaType) {
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".png"
	}
}

// readClipboardImage returns the clipboard picture bytes and media type from
// the first backend that holds one.
func readClipboardImage(ctx context.Context, backends []clipboardBackend) (data []byte, mediaType string, err error) {
	for _, backend := range backends {
		types, err := backend.list(ctx)
		if err != nil {
			continue
		}
		mediaType, ok := preferredImageType(types)
		if !ok {
			continue
		}
		data, err := backend.read(ctx, mediaType)
		if err != nil || len(data) == 0 {
			continue
		}
		return data, mediaType, nil
	}
	return nil, "", fmt.Errorf("clipboard has no image")
}

// pasteClipboardImage reads the clipboard picture, writes it to a temporary
// file, and inserts that path into the draft. It runs inline on the loop: the
// backend call is bounded by clipboardTimeout and the insert must stay ordered
// with the keys typed after it, so no worker goroutine is worth the queue.
func (a *App) pasteClipboardImage() {
	data, mediaType, err := readClipboardImage(context.Background(), clipboardBackends())
	if err != nil {
		return
	}
	path, err := writeClipboardImage(data, mediaType)
	if err != nil {
		return
	}
	a.Composer.Insert(path)
}

// writeClipboardImage stores clipboard bytes in a temporary file and returns
// its path. A terminal carries no image bytes in a paste, so the path is what
// the agent can read. The file stays for the turn to attach it; the system
// temp cleaner owns it afterwards, the way pi leaves its clipboard files.
func writeClipboardImage(data []byte, mediaType string) (string, error) {
	file, err := os.CreateTemp("", "ox-clipboard-*"+extensionForMime(mediaType))
	if err != nil {
		return "", err
	}
	path := file.Name()
	if _, err := file.Write(data); err != nil {
		file.Close()
		os.Remove(path)
		return "", err
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}
