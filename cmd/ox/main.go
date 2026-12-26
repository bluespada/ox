package main

import (
	"fmt"
	"os"

	"github.com/bluespada/ox/internal/cli"
)

var version = "dev"

func main() {
	cmd := cli.New(version, nil)
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "ox:", err)
		os.Exit(1)
	}
}
