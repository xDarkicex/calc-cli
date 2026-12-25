// SPDX-License-Identifier: GPL-3.0-or-later

// Command calc is a deterministic math and bitwise calculator for agents.
package main

import (
	"os"

	"github.com/xDarkicex/calc-cli/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
