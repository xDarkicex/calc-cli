// SPDX-License-Identifier: GPL-3.0-or-later

// Package cli implements the calc command-line interface and its JSON
// contract for agents.
package cli

import (
	"io"

	"github.com/xDarkicex/calc-cli/calc"
)

// Version is the CLI version. Override at build time with
//
//	-ldflags "-X github.com/xDarkicex/calc-cli/internal/cli.Version=1.2.3"
var Version = "0.1.0"

// Process exit codes. They are part of the CLI contract and are documented in
// README.md and CLAUDE.md.
const (
	ExitOK      = 0
	ExitEval    = 1
	ExitUsage   = 2
	ExitTimeout = 3
	ExitBackend = 4
	ExitIO      = 5
)

var defaultEngine = calc.New()

// Run executes the CLI with explicit streams and returns the process exit
// code. Keeping streams injectable makes exit codes and JSON output fully
// testable without spawning subprocesses.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	formatHint := detectFormatHint(args)
	cfg, err := parseCLI(args)
	if err != nil {
		fail := &cliFailure{code: "usage_error", message: err.Error(), exit: ExitUsage}
		return reportFailure(formatHint, stdout, stderr, fail, nil, "")
	}
	if cfg.help || cfg.command == cmdHelp {
		return writeHelp(stdout)
	}
	if cfg.version || cfg.command == cmdVersion {
		return writeVersion(stdout, cfg.format)
	}
	if err := cfg.opts.Validate(); err != nil {
		fail := &cliFailure{code: "usage_error", message: err.Error(), exit: ExitUsage}
		return reportFailure(cfg.format, stdout, stderr, fail, nil, "")
	}
	if cfg.command == cmdBatch {
		return runBatch(cfg, stdin, stdout, stderr)
	}
	return runEval(cfg, stdin, stdout, stderr)
}
