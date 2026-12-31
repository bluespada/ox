package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/bluespada/ox/internal/auth"
	"github.com/bluespada/ox/internal/config"
)

// AuthStore is the seam the auth subcommands drive. *auth.Resolver
// satisfies it; tests inject a fake.
type AuthStore interface {
	Store(providerID, value string) (string, error)
	Delete(providerID string) error
	Source(providerID, cfgKey string) (string, error)
}

// AuthDeps wires the auth subcommands: the store, the password
// reader, and the configured key lookup for status. Nil fields fall
// back to production defaults in NewAuthCommand.
type AuthDeps struct {
	Store        AuthStore
	ReadPassword func(fd int) ([]byte, error)
	ConfigKey    func(providerID string) string
}

// NewAuthCommand builds the "ox auth" tree: set, delete, status.
// set prompts with echo off on a tty; piped stdin is read whole.
func NewAuthCommand(deps AuthDeps) *Command {
	if deps.Store == nil {
		deps.Store = auth.DefaultResolver()
	}
	if deps.ReadPassword == nil {
		deps.ReadPassword = term.ReadPassword
	}
	if deps.ConfigKey == nil {
		deps.ConfigKey = defaultAuthConfigKey // defined below
	}
	authCmd := &Command{Use: "auth", Short: "manage provider credentials (keyring, env, file)"}
	set := &Command{
		Use:   "set <provider-id>",
		Short: "store a provider API key in the keyring (or auth.json)",
		RunE: func(_ context.Context, cmd *Command, args []string) error {
			provider, err := authProviderArg(args)
			if err != nil {
				return err
			}
			value, err := readAuthSecret(cmd, deps.ReadPassword)
			if err != nil {
				return err
			}
			tier, err := deps.Store.Store(provider, value)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.Out(), "%s: stored in %s\n", provider, tier)
			return nil
		},
	}
	del := &Command{
		Use:   "delete <provider-id>",
		Short: "remove a provider API key from keyring and auth.json",
		RunE: func(_ context.Context, cmd *Command, args []string) error {
			provider, err := authProviderArg(args)
			if err != nil {
				return err
			}
			if err := deps.Store.Delete(provider); err != nil {
				return err
			}
			fmt.Fprintf(cmd.Out(), "%s: deleted\n", provider)
			return nil
		},
	}
	status := &Command{
		Use:   "status <provider-id>",
		Short: "show which credential tier wins (never the value)",
		RunE: func(_ context.Context, cmd *Command, args []string) error {
			provider, err := authProviderArg(args)
			if err != nil {
				return err
			}
			src, err := deps.Store.Source(provider, deps.ConfigKey(provider))
			if err != nil {
				return err
			}
			if src == "" {
				fmt.Fprintf(cmd.Out(), "%s: no credential (anonymous)\n", provider)
			} else {
				fmt.Fprintf(cmd.Out(), "%s: %s\n", provider, src)
			}
			return nil
		},
	}
	authCmd.AddCommand(set, del, status)
	return authCmd
}

func authProviderArg(args []string) (string, error) {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return "", errors.New("auth: usage: ox auth <set|delete|status> <provider-id>")
	}
	return strings.TrimSpace(args[0]), nil
}

// readAuthSecret reads the credential with echo off when stdin is a
// tty, and the first line otherwise. An empty secret is an error.
func readAuthSecret(cmd *Command, readPassword func(int) ([]byte, error)) (string, error) {
	f, _ := cmd.In().(*os.File)
	if f != nil && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(cmd.Out(), "API key: ")
		raw, err := readPassword(int(f.Fd()))
		fmt.Fprintln(cmd.Out())
		if err != nil {
			return "", fmt.Errorf("auth: read key: %w", err)
		}
		value := strings.TrimSpace(string(raw))
		if value == "" {
			return "", errors.New("auth: empty API key")
		}
		return value, nil
	}
	line, err := bufio.NewReader(cmd.In()).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("auth: read key: %w", err)
	}
	value := strings.TrimSpace(line)
	if value == "" {
		return "", errors.New("auth: empty API key")
	}
	return value, nil
}

// defaultAuthConfigKey returns the provider's configured key from
// the merged models config, or an empty string when it has none.
func defaultAuthConfigKey(providerID string) string {
	cwd, _ := os.Getwd()
	snapshot, err := config.Load(cwd)
	if err != nil || snapshot == nil || snapshot.Models == nil {
		return ""
	}
	if p, ok := snapshot.Models.Providers[providerID]; ok {
		return p.Key
	}
	return ""
}
