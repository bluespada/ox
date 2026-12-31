package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runMCP(t *testing.T, home string, args ...string) (string, error) {
	t.Helper()
	t.Setenv("HOME", home)
	root := &Command{Use: "ox", Short: "root", RunE: func(context.Context, *Command, []string) error { return nil }}
	root.AddCommand(NewMCPCommand(MCPDeps{}))
	var out bytes.Buffer
	root.SetArgs(args)
	root.SetOut(&out)
	err := root.ExecuteContext(context.Background())
	return out.String(), err
}

func TestShouldWriteStdioServerWhenAddCalled(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	t.Chdir(cwd)
	out, err := runMCP(t, home, "mcp", "add", "exa", "--command", "/bin/true -x")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "written") {
		t.Fatalf("out = %q", out)
	}
	data, err := os.ReadFile(filepath.Join(cwd, ".ox", "mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "exa") {
		t.Fatalf("file = %s", data)
	}
}

func TestShouldRemoveServerWhenRemoveCalled(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	t.Chdir(cwd)
	if _, err := runMCP(t, home, "mcp", "add", "exa", "--command", "/bin/true"); err != nil {
		t.Fatal(err)
	}
	out, err := runMCP(t, home, "mcp", "remove", "exa")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "removed") {
		t.Fatalf("out = %q", out)
	}
}

func TestShouldRejectAddWithoutTransportWhenNoCommandOrURL(t *testing.T) {
	if _, err := runMCP(t, t.TempDir(), "mcp", "add", "exa"); err == nil {
		t.Fatal("want error")
	}
}

func TestShouldListNoServersWhenNoneConfigured(t *testing.T) {
	t.Chdir(t.TempDir())
	out, err := runMCP(t, t.TempDir(), "mcp", "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "NAME") {
		t.Fatalf("out = %q", out)
	}
}
