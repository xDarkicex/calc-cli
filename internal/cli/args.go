// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/xDarkicex/calc-cli/calc"
)

const (
	cmdEval    = "eval"
	cmdBatch   = "batch"
	cmdVersion = "version"
	cmdHelp    = "help"

	formatJSON = "json"
	formatText = "text"
)

type cliConfig struct {
	command    string
	opts       calc.Options
	format     string
	positional []string
	help       bool
	version    bool
}

func defaultConfig() cliConfig {
	return cliConfig{
		command: cmdEval,
		opts:    calc.DefaultOptions(),
		format:  formatJSON,
	}
}

func parseCLI(args []string) (cliConfig, error) {
	cfg := defaultConfig()
	rest := args
	if len(args) > 0 {
		if cmd, ok := parseCommand(args[0]); ok {
			cfg.command = cmd
			rest = args[1:]
		}
	}
	positional, err := parseFlags(rest, &cfg)
	if err != nil {
		return cfg, err
	}
	cfg.positional = positional
	return cfg, nil
}

func parseCommand(tok string) (string, bool) {
	switch tok {
	case cmdEval, cmdBatch, cmdVersion, cmdHelp:
		return tok, true
	default:
		return "", false
	}
}

func parseFlags(args []string, cfg *cliConfig) ([]string, error) {
	positional := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if err := consumeToken(args, &i, cfg, &positional); err != nil {
			return nil, err
		}
	}
	return positional, nil
}

func consumeToken(args []string, i *int, cfg *cliConfig, positional *[]string) error {
	tok := args[*i]
	if tok == "-h" {
		cfg.help = true
		return nil
	}
	if !strings.HasPrefix(tok, "--") {
		*positional = append(*positional, tok)
		return nil
	}
	name, value, hasValue := splitFlag(tok)
	if !hasValue {
		if handleBoolFlag(name, cfg) {
			return nil
		}
		if !isValueFlag(name) {
			return fmt.Errorf("unknown flag --%s", name)
		}
		if *i+1 >= len(args) {
			return fmt.Errorf("flag --%s requires a value", name)
		}
		*i = *i + 1
		value = args[*i]
	}
	return applyValueFlag(cfg, name, value)
}

func isValueFlag(name string) bool {
	switch name {
	case "precision", "timeout-ms", "base", "bits", "fraction", "angle", "format":
		return true
	default:
		return false
	}
}

func splitFlag(tok string) (name, value string, hasValue bool) {
	return strings.Cut(tok[2:], "=")
}

func handleBoolFlag(name string, cfg *cliConfig) bool {
	switch name {
	case "help":
		cfg.help = true
	case "version":
		cfg.version = true
	case "exact":
		cfg.opts.Exact = true
	default:
		return false
	}
	return true
}

func applyValueFlag(cfg *cliConfig, name, value string) error {
	if handled, err := applyIntFlag(cfg, name, value); handled {
		return err
	}
	switch name {
	case "fraction":
		return applyFractionFlag(&cfg.opts, value)
	case "angle":
		return applyAngleFlag(&cfg.opts, value)
	case "format":
		return applyFormatFlag(cfg, value)
	default:
		return fmt.Errorf("unknown flag --%s", name)
	}
}

func applyIntFlag(cfg *cliConfig, name, value string) (bool, error) {
	var target *int
	switch name {
	case "precision":
		target = &cfg.opts.Precision
	case "timeout-ms":
		target = &cfg.opts.TimeoutMS
	case "base":
		target = &cfg.opts.Base
	case "bits":
		target = &cfg.opts.Bits
	default:
		return false, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return true, fmt.Errorf("invalid --%s %q: must be an integer", name, value)
	}
	*target = n
	return true, nil
}

func applyFractionFlag(opts *calc.Options, value string) error {
	mode, ok := calc.ParseFraction(value)
	if !ok {
		return fmt.Errorf("invalid --fraction %q (want auto, decimal, or rational)", value)
	}
	opts.Fraction = mode
	return nil
}

func applyAngleFlag(opts *calc.Options, value string) error {
	mode, ok := calc.ParseAngle(value)
	if !ok {
		return fmt.Errorf("invalid --angle %q (want rad, deg, or grad)", value)
	}
	opts.Angle = mode
	return nil
}

func applyFormatFlag(cfg *cliConfig, value string) error {
	if value != formatJSON && value != formatText {
		return fmt.Errorf("invalid --format %q (want json or text)", value)
	}
	cfg.format = value
	return nil
}

// detectFormatHint finds the last --format value even when parsing later
// fails, so usage errors are rendered in the format the caller asked for.
func detectFormatHint(args []string) string {
	hint := formatJSON
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			break
		}
		if args[i] == "--format" && i+1 < len(args) {
			i++
			hint = knownFormat(args[i], hint)
			continue
		}
		if value, ok := strings.CutPrefix(args[i], "--format="); ok {
			hint = knownFormat(value, hint)
		}
	}
	return hint
}

func knownFormat(value, fallback string) string {
	if value == formatJSON || value == formatText {
		return value
	}
	return fallback
}
