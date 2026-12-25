// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/xDarkicex/calc-cli/calc"
)

const stdinExpressionLimit = int64(calc.MaxExpressionBytes) + 2

func runEval(cfg cliConfig, stdin io.Reader, stdout, stderr io.Writer) int {
	expr, fail := readExpression(cfg.positional, stdin)
	if fail != nil {
		return reportFailure(cfg.format, stdout, stderr, fail, nil, "")
	}
	ws := calc.NewWorkspace()
	res, err := defaultEngine.Eval(expr, cfg.opts, ws)
	if cfg.format == formatText {
		return respondEvalText(stdout, stderr, res, err)
	}
	return respondEvalJSON(stdout, stderr, expr, cfg.opts, res, err)
}

func respondEvalText(stdout, stderr io.Writer, res calc.Result, err error) int {
	if err != nil {
		return writeTextFailure(stderr, failureFromResult(res, err))
	}
	if _, werr := fmt.Fprintf(stdout, "%s\n", res.Result); werr != nil {
		return writeFailureStderr(stderr, werr)
	}
	return ExitOK
}

func respondEvalJSON(stdout, stderr io.Writer, expr string, opts calc.Options, res calc.Result, err error) int {
	if err != nil {
		fail := failureFromResult(res, err)
		return reportFailure(formatJSON, stdout, stderr, fail, nil, expr)
	}
	resp := newSuccessResponse(nil, expr, opts, res)
	if werr := writeJSONLine(stdout, resp); werr != nil {
		return writeFailureStderr(stderr, werr)
	}
	return ExitOK
}

func readExpression(args []string, stdin io.Reader) (string, *cliFailure) {
	if len(args) == 0 {
		if isTerminal(stdin) {
			return "", &cliFailure{code: "usage_error", message: "no expression provided; pass an expression or pipe one on stdin", exit: ExitUsage}
		}
		return readExpressionFromStdin(stdin)
	}
	if len(args) == 1 && args[0] == "-" {
		return readExpressionFromStdin(stdin)
	}
	trimmed := strings.TrimSpace(strings.Join(args, " "))
	if trimmed == "" {
		return "", &cliFailure{code: "usage_error", message: "expression is empty", exit: ExitUsage}
	}
	return trimmed, nil
}

func readExpressionFromStdin(stdin io.Reader) (string, *cliFailure) {
	data, err := io.ReadAll(io.LimitReader(stdin, stdinExpressionLimit))
	if err != nil {
		return "", &cliFailure{code: "io_error", message: "failed to read expression from stdin: " + err.Error(), exit: ExitIO}
	}
	if len(data) == int(stdinExpressionLimit) {
		more, readErr := stdinHasMore(stdin)
		if readErr != nil {
			return "", &cliFailure{code: "io_error", message: "failed to read expression from stdin: " + readErr.Error(), exit: ExitIO}
		}
		if more {
			return "", expressionLimitFailure()
		}
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return "", &cliFailure{code: "usage_error", message: "no expression provided on stdin", exit: ExitUsage}
	}
	if len(trimmed) > calc.MaxExpressionBytes {
		return "", expressionLimitFailure()
	}
	return trimmed, nil
}

func stdinHasMore(stdin io.Reader) (bool, error) {
	var probe [1]byte
	n, err := stdin.Read(probe[:])
	if n > 0 {
		return true, nil
	}
	if err == nil || err == io.EOF {
		return false, nil
	}
	return false, err
}

func expressionLimitFailure() *cliFailure {
	return &cliFailure{code: "limit_exceeded", message: "expression exceeds 8192-byte limit", exit: ExitEval}
}

func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
