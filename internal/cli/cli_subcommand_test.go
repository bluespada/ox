package cli

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

func daemonTree(t *testing.T, got *[]string) *Command {
	t.Helper()
	root := &Command{Use: "ox [flag] [prompt]", Short: "root", RunE: func(context.Context, *Command, []string) error { return nil }}
	daemon := &Command{Use: "daemon", Short: "control the daemon", Aliases: []string{"d"}}
	var ipc, udp bool
	var port, hostname string
	start := &Command{
		Use:   "start",
		Short: "start the daemon",
		RunE: func(ctx context.Context, cmd *Command, args []string) error {
			*got = append([]string{hostname, port}, args...)
			return nil
		},
	}
	start.Flags().BoolVar(&ipc, "ipc", false, "enable ipc")
	start.Flags().BoolVar(&udp, "udp", false, "enable udp")
	start.Flags().StringVar(&port, "port", "", "listen port")
	start.Flags().StringVar(&hostname, "hostname", "localhost", "listen host")
	daemon.AddCommand(start)
	root.AddCommand(daemon)
	return root
}

func TestShouldDispatchNestedSubcommandsAndTheirFlags(t *testing.T) {
	var got []string
	cmd := daemonTree(t, &got)
	cmd.SetArgs([]string{"daemon", "start", "--ipc", "--udp", "--port", "9000", "--hostname", "box", "extra"})
	cmd.SetOut(io.Discard)

	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("Execute error: %v", err)
	}
	if len(got) != 3 || got[0] != "box" || got[1] != "9000" || got[2] != "extra" {
		t.Errorf("run got %q, want [box 9000 extra]", got)
	}
}

func TestShouldResolveChildByAliasWhenGiven(t *testing.T) {
	var got []string
	cmd := daemonTree(t, &got)
	cmd.SetArgs([]string{"d", "start"})
	cmd.SetOut(io.Discard)

	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("Execute error: %v", err)
	}
}

func TestShouldPrintFullPathWhenSubcommandHelpShown(t *testing.T) {
	var got []string
	cmd := daemonTree(t, &got)
	var out bytes.Buffer
	cmd.SetArgs([]string{"daemon", "start", "--help"})
	cmd.SetOut(&out)

	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("Execute error: %v", err)
	}
	if !strings.Contains(out.String(), "Usage:\n  ox daemon start\n") {
		t.Errorf("help missing full usage path: %q", out.String())
	}
}

func TestShouldListNestedSubcommandsInParentHelp(t *testing.T) {
	var got []string
	cmd := daemonTree(t, &got)
	var out bytes.Buffer
	cmd.SetArgs([]string{"daemon", "--help"})
	cmd.SetOut(&out)

	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("Execute error: %v", err)
	}
	if !strings.Contains(out.String(), "daemon start") {
		t.Errorf("help missing nested command line: %q", out.String())
	}
}

func TestShouldReturnErrorWhenUnknownSubcommandOfParentWithoutRun(t *testing.T) {
	var got []string
	cmd := daemonTree(t, &got)
	cmd.SetArgs([]string{"daemon", "bogus"})
	cmd.SetOut(io.Discard)

	err := cmd.ExecuteContext(context.Background())
	if err == nil || err.Error() != `unknown command "bogus" for "ox daemon"` {
		t.Errorf("Execute error = %v, want unknown command", err)
	}
}
