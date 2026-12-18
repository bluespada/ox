package main

import (
	"context"
	"fmt"
	"os"

	"github.com/bluespada/ox/internal/cli"
)

var version = "dev"

func main() {
	cmd := cli.New(version, func(ctx context.Context, cmd *cli.Command, opts cli.Options, args []string) error {
		if opts.Models {
			fmt.Fprintln(cmd.Out(), "models: none configured yet")
			return nil
		}
		if opts.Prompt == "" {
			return fmt.Errorf("no prompt; pass one as an argument or --prompt")
		}
		fmt.Fprintf(cmd.Out(), "prompt: %s\n", opts.Prompt)
		fmt.Fprintf(cmd.Out(), "model: %s\n", opts.Model)
		fmt.Fprintf(cmd.Out(), "effort: %s\n", opts.Effort)
		fmt.Fprintf(cmd.Out(), "no-session: %t\n", opts.NoSession)
		fmt.Fprintf(cmd.Out(), "no-skills: %t\n", opts.NoSkills)
		fmt.Fprintf(cmd.Out(), "no-tools: %t\n", opts.NoTools)
		return nil
	})
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "ox:", err)
		os.Exit(1)
	}
}
