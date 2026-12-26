// SPDX-License-Identifier: GPL-3.0-or-later

// Package calc is a deterministic, embeddable math and bitwise calculator
// backed by libqalculate through a small C ABI trampoline.
//
// The hot path (Engine.Eval) performs no Go heap allocations: callers supply a
// reusable Workspace, and the returned Result slices alias that workspace
// until the next Eval on the same Workspace.
package calc

/*
#cgo pkg-config: libqalculate gmp mpfr
#cgo CXXFLAGS: -std=c++17
#cgo linux LDFLAGS: -lstdc++
#cgo freebsd openbsd netbsd LDFLAGS: -lc++
#include <stdint.h>
#include "calc_shim.h"
*/
import "C"

import (
	"strings"
	"sync"
	"unsafe"
)

// Limits shared with calc_shim.h. They are verified from Go tests through
// calc_shim_limits so the two sides cannot drift silently.
const (
	MaxExpressionBytes = 8192
	MaxResultBytes     = 65536
	MaxParsedBytes     = 16384
	MaxWarningBytes    = 4096
	MaxNestingDepth    = 128
	MaxOperatorRun     = 128
)

const (
	resultFlagApproximate uint32 = 1 << 0
	resultFlagComparison  uint32 = 1 << 1
	tooLongMessage               = "expression exceeds 8192-byte limit"
	tooDeepMessage               = "expression exceeds 128 nesting levels"
	tooManyOpsMessage            = "expression contains an excessive operator run"
	invalidLengthsMessage        = "backend returned invalid buffer lengths"
	initMessage                  = "libqalculate backend failed to initialize"
)

// Workspace holds the caller-owned output buffers used by Eval. It is not safe
// for concurrent use; give each goroutine its own Workspace. The zero value is
// ready to use.
type Workspace struct {
	result  [MaxResultBytes]byte
	parsed  [MaxParsedBytes]byte
	warning [MaxWarningBytes]byte
	// Output metadata lives in the workspace too: passing pointers to local
	// variables into cgo would make them escape and allocate once per call.
	resultLen  uint32
	parsedLen  uint32
	warningLen uint32
	flags      uint32
	warnLen    int
}

// NewWorkspace returns a ready-to-use workspace. It is allocated once and then
// reused for every evaluation.
func NewWorkspace() *Workspace {
	return &Workspace{}
}

func (w *Workspace) reset() {
	w.warnLen = 0
}

func (w *Workspace) setWarning(text string) {
	w.warnLen = copy(w.warning[:], text)
}

func (w *Workspace) appendWarning(text string) {
	if w.warnLen >= len(w.warning) {
		return
	}
	n := copy(w.warning[w.warnLen:], text)
	w.warnLen += n
}

func (w *Workspace) warningBytes() []byte {
	return w.warning[:w.warnLen]
}

// Result is the outcome of one evaluation. Result, Parsed, and Warning alias
// the Workspace passed to Eval and are valid only until that Workspace is
// reused.
type Result struct {
	Result      []byte
	Parsed      []byte
	Warning     []byte
	Approximate bool
	Comparison  bool
	Status      Status
}

var (
	backendMu   sync.Mutex
	initOnce    sync.Once
	initFailed  bool
	initErrText string
)

// Engine evaluates expressions. All Engine values share the process-wide
// libqalculate Calculator singleton, so calls are serialized by a package
// mutex even across different Engine values. The zero value is ready to use.
type Engine struct{}

// New returns an Engine.
func New() *Engine {
	return &Engine{}
}

func ensureInit() bool {
	initOnce.Do(func() {
		var errbuf [512]C.char
		if C.calc_shim_init(&errbuf[0], C.size_t(len(errbuf))) != 0 {
			initFailed = true
			initErrText = C.GoString(&errbuf[0])
			if initErrText == "" {
				initErrText = initMessage
			}
		}
	})
	return !initFailed
}

// BackendVersion reports the linked libqalculate version.
func BackendVersion() string {
	return C.GoString(C.calc_shim_backend_version())
}

// shimLimits exports the C-side compile-time limits for the drift test.
func shimLimits() (maxExpr, maxResult, maxParsed, maxWarning, maxNesting, maxOpRun uint32) {
	var expr, result, parsed, warning, nesting, opRun C.uint32_t
	C.calc_shim_limits(&expr, &result, &parsed, &warning, &nesting, &opRun)
	return uint32(expr), uint32(result), uint32(parsed), uint32(warning), uint32(nesting), uint32(opRun)
}

// Eval evaluates expr with opts and writes output into ws.
//
// It returns a typed *Result plus a sentinel error on failure. On failure the
// returned Result.Warning carries a human-readable reason when one is
// available. All Go allocations happen on first use (backend initialization);
// steady-state calls allocate nothing on the Go heap.
func (e *Engine) Eval(expr string, opts Options, ws *Workspace) (Result, error) {
	if ws == nil {
		return Result{Status: StatusInvalidArg}, ErrNilWorkspace
	}
	ws.reset()
	if err := opts.Validate(); err != nil {
		return Result{Status: StatusInvalidArg}, err
	}

	expr = strings.TrimSpace(expr)
	if expr == "" {
		return Result{Status: StatusSyntax}, ErrSyntax
	}
	if len(expr) > MaxExpressionBytes {
		ws.setWarning(tooLongMessage)
		return Result{Status: StatusTooLarge, Warning: ws.warningBytes()}, ErrTooLarge
	}
	if nestingExceeds(expr) {
		ws.setWarning(tooDeepMessage)
		return Result{Status: StatusTooLarge, Warning: ws.warningBytes()}, ErrTooLarge
	}
	if operatorRunExceeds(expr) {
		ws.setWarning(tooManyOpsMessage)
		return Result{Status: StatusTooLarge, Warning: ws.warningBytes()}, ErrTooLarge
	}
	if err := checkPolicy(expr, ws); err != nil {
		return Result{Status: StatusBlocked, Warning: ws.warningBytes()}, err
	}

	backendMu.Lock()
	defer backendMu.Unlock()

	if !ensureInit() {
		ws.setWarning(initErrText)
		return Result{Status: StatusInit, Warning: ws.warningBytes()}, ErrBackend
	}
	return evalLocked(expr, opts, ws)
}

func evalLocked(expr string, opts Options, ws *Workspace) (Result, error) {
	exact := C.int32_t(0)
	if opts.Exact {
		exact = 1
	}
	status := C.calc_shim_eval(
		(*C.char)(unsafe.Pointer(unsafe.StringData(expr))), C.size_t(len(expr)),
		C.uint32_t(opts.TimeoutMS), C.int32_t(opts.Precision), C.int32_t(opts.Base),
		C.int32_t(opts.Bits), C.int32_t(opts.Fraction), C.int32_t(opts.Angle),
		exact,
		(*C.char)(unsafe.Pointer(&ws.result[0])), C.size_t(len(ws.result)),
		(*C.uint32_t)(unsafe.Pointer(&ws.resultLen)),
		(*C.char)(unsafe.Pointer(&ws.parsed[0])), C.size_t(len(ws.parsed)),
		(*C.uint32_t)(unsafe.Pointer(&ws.parsedLen)),
		(*C.char)(unsafe.Pointer(&ws.warning[0])), C.size_t(len(ws.warning)),
		(*C.uint32_t)(unsafe.Pointer(&ws.warningLen)),
		(*C.uint32_t)(unsafe.Pointer(&ws.flags)),
	)

	res := Result{
		Status:      Status(status),
		Approximate: ws.flags&resultFlagApproximate != 0,
		Comparison:  ws.flags&resultFlagComparison != 0,
	}
	if !lengthsFit(ws) {
		ws.setWarning(invalidLengthsMessage)
		res.Status = StatusBackend
		res.Warning = ws.warningBytes()
		return res, ErrBackend
	}
	ws.warnLen = int(ws.warningLen)
	res.Warning = ws.warningBytes()
	if res.Status != StatusOK {
		res.Approximate = false
		res.Comparison = false
		return res, errorForStatus(res.Status)
	}
	res.Result = ws.result[:int(ws.resultLen)]
	res.Parsed = ws.parsed[:int(ws.parsedLen)]
	return res, nil
}

func lengthsFit(ws *Workspace) bool {
	if int(ws.resultLen) > len(ws.result) || int(ws.parsedLen) > len(ws.parsed) {
		return false
	}
	return int(ws.warningLen) <= len(ws.warning)
}

// nestingExceeds bounds bracket nesting so libqalculate's recursive parser
// cannot overflow the stack on untrusted input.
func nestingExceeds(expr string) bool {
	depth := 0
	for i := 0; i < len(expr); i++ {
		delta := bracketDelta(expr[i])
		if delta == 0 {
			continue
		}
		depth = max(0, depth+delta)
		if depth > MaxNestingDepth {
			return true
		}
	}
	return false
}

// operatorRunExceeds bounds consecutive operator/punctuation runs; a long
// run (e.g. thousands of '|' characters) also overflows libqalculate's
// recursive parser.
func operatorRunExceeds(expr string) bool {
	run := 0
	for i := 0; i < len(expr); i++ {
		if isOperatorByte(expr[i]) {
			run++
			if run > MaxOperatorRun {
				return true
			}
			continue
		}
		run = 0
	}
	return false
}

func isOperatorByte(b byte) bool {
	return strings.IndexByte("+-*/^%&|~!<>=?:.,;\\", b) >= 0
}
