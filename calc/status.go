// SPDX-License-Identifier: GPL-3.0-or-later

package calc

import "errors"

// Status classifies an evaluation outcome. Values 0..7 mirror calc_shim.h;
// StatusBlocked is produced by the Go-side deterministic policy and by the
// shim's final save() guard.
type Status int32

const (
	StatusOK         Status = 0
	StatusSyntax     Status = 1
	StatusTimeout    Status = 2
	StatusBackend    Status = 3
	StatusTooLarge   Status = 4
	StatusInvalidArg Status = 5
	StatusInit       Status = 6
	StatusBlocked    Status = 7
)

// Sentinel errors. They are package-level values so hot-path error returns
// never allocate.
var (
	ErrSyntax       = errors.New("invalid expression")
	ErrTimeout      = errors.New("calculation timed out")
	ErrBackend      = errors.New("calculation backend error")
	ErrTooLarge     = errors.New("size limit exceeded")
	ErrInvalidArg   = errors.New("invalid argument")
	ErrBlocked      = errors.New("expression uses a disabled nondeterministic or stateful construct")
	ErrNilWorkspace = errors.New("nil workspace")
)

func errorForStatus(status Status) error {
	switch status {
	case StatusOK:
		return nil
	case StatusSyntax:
		return ErrSyntax
	case StatusTimeout:
		return ErrTimeout
	case StatusBackend, StatusInit:
		return ErrBackend
	case StatusTooLarge:
		return ErrTooLarge
	case StatusInvalidArg:
		return ErrInvalidArg
	case StatusBlocked:
		return ErrBlocked
	default:
		return ErrBackend
	}
}

// String returns a stable name for status.
func (s Status) String() string {
	switch s {
	case StatusOK:
		return "ok"
	case StatusSyntax:
		return "syntax_error"
	case StatusTimeout:
		return "timeout"
	case StatusBackend:
		return "backend_error"
	case StatusTooLarge:
		return "limit_exceeded"
	case StatusInvalidArg:
		return "invalid_argument"
	case StatusInit:
		return "init_error"
	case StatusBlocked:
		return "blocked_expression"
	default:
		return "unknown"
	}
}
