// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/xDarkicex/calc-cli/calc"
)

type cliFailure struct {
	code    string
	message string
	exit    int
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type successResponse struct {
	OK          bool            `json:"ok"`
	ID          json.RawMessage `json:"id,omitempty"`
	Expression  string          `json:"expression"`
	Result      string          `json:"result"`
	Parsed      string          `json:"parsed,omitempty"`
	Approximate bool            `json:"approximate"`
	Comparison  bool            `json:"comparison"`
	Precision   int             `json:"precision"`
	Base        int             `json:"base"`
	Bits        int             `json:"bits"`
	Fraction    string          `json:"fraction"`
	Angle       string          `json:"angle"`
	Exact       bool            `json:"exact,omitempty"`
}

type failureResponse struct {
	OK         bool            `json:"ok"`
	ID         json.RawMessage `json:"id,omitempty"`
	Expression string          `json:"expression,omitempty"`
	Error      apiError        `json:"error"`
	ExitCode   int             `json:"exit_code"`
}

type versionResponse struct {
	OK           bool   `json:"ok"`
	Name         string `json:"name"`
	Version      string `json:"version"`
	Libqalculate string `json:"libqalculate"`
}

func newSuccessResponse(id json.RawMessage, expr string, opts calc.Options, res calc.Result) successResponse {
	return successResponse{
		OK:          true,
		ID:          id,
		Expression:  expr,
		Result:      string(res.Result),
		Parsed:      string(res.Parsed),
		Approximate: res.Approximate,
		Comparison:  res.Comparison,
		Precision:   opts.Precision,
		Base:        opts.Base,
		Bits:        opts.Bits,
		Fraction:    opts.Fraction.String(),
		Angle:       opts.Angle.String(),
		Exact:       opts.Exact,
	}
}

func newFailureResponse(id json.RawMessage, fail *cliFailure) failureResponse {
	return failureResponse{
		OK:       false,
		ID:       id,
		Error:    apiError{Code: fail.code, Message: fail.message},
		ExitCode: fail.exit,
	}
}

func failureFromResult(res calc.Result, err error) *cliFailure {
	code, exit := classifyError(err)
	message := string(res.Warning)
	if message == "" {
		message = err.Error()
	}
	return &cliFailure{code: code, message: message, exit: exit}
}

func classifyError(err error) (code string, exit int) {
	switch {
	case errors.Is(err, calc.ErrSyntax):
		return "invalid_expression", ExitEval
	case errors.Is(err, calc.ErrBlocked):
		return "blocked_expression", ExitEval
	case errors.Is(err, calc.ErrTooLarge):
		return "limit_exceeded", ExitEval
	case errors.Is(err, calc.ErrTimeout):
		return "timeout", ExitTimeout
	case errors.Is(err, calc.ErrInvalidArg):
		return "usage_error", ExitUsage
	default:
		return "backend_error", ExitBackend
	}
}

func writeJSONLine(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// reportFailure renders a top-level or single-expression failure in the
// requested format. JSON failures go to stdout so agents always get one
// machine-readable object; human text failures go to stderr.
func reportFailure(format string, stdout, stderr io.Writer, fail *cliFailure, id json.RawMessage, expr string) int {
	if format == formatText {
		return writeTextFailure(stderr, fail)
	}
	resp := newFailureResponse(id, fail)
	resp.Expression = expr
	if err := writeJSONLine(stdout, resp); err != nil {
		return writeFailureStderr(stderr, err)
	}
	return fail.exit
}

func writeTextFailure(stderr io.Writer, fail *cliFailure) int {
	if fail.exit == ExitUsage {
		if _, err := fmt.Fprintf(stderr, "calc: %s\n%s\n", fail.message, shortUsage); err != nil {
			return ExitIO
		}
		return fail.exit
	}
	if _, err := fmt.Fprintf(stderr, "calc: %s\n", fail.message); err != nil {
		return ExitIO
	}
	return fail.exit
}

func writeFailureStderr(stderr io.Writer, err error) int {
	_, _ = fmt.Fprintf(stderr, "calc: failed to write output: %v\n", err)
	return ExitIO
}

func writeVersion(stdout io.Writer, format string) int {
	backend := calc.BackendVersion()
	if format == formatText {
		if _, err := fmt.Fprintf(stdout, "calc %s (libqalculate %s)\n", Version, backend); err != nil {
			return ExitIO
		}
		return ExitOK
	}
	resp := versionResponse{
		OK:           true,
		Name:         "calc",
		Version:      Version,
		Libqalculate: backend,
	}
	if err := writeJSONLine(stdout, resp); err != nil {
		return ExitIO
	}
	return ExitOK
}
