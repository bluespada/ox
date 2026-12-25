package main

import (
	"context"
	"fmt"
	"os"

	"github.com/bluespada/ox/internal/app"
	"github.com/bluespada/ox/internal/cli"
)

var version = "dev"

func main() {
	cmd := cli.New(version, func(ctx context.Context, cmd *cli.Command, opts cli.Options, args []string) error {
		return app.Run(ctx, app.Options{
			Model:      opts.Model,
			Effort:     opts.Effort,
			Models:     opts.Models,
			Prompt:     opts.Prompt,
			NoSkills:   opts.NoSkills,
			NoSession:  opts.NoSession,
			NoTools:    opts.NoTools,
			DebugPprof: opts.DebugPprof,
		}, os.Stdin, cmd.Out(), cmd.Err())
	})
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "ox:", err)
		os.Exit(1)
	}
}
