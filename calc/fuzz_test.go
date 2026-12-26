// SPDX-License-Identifier: GPL-3.0-or-later

package calc

import (
	"bytes"
	"errors"
	"testing"
)

// Fuzzing uses a short timeout so pathological expressions cannot stall a run.
const fuzzTimeoutMS = 100

func fuzzOptions() Options {
	opts := DefaultOptions()
	opts.TimeoutMS = fuzzTimeoutMS
	return opts
}

// FuzzEval checks the Engine.Eval contract over arbitrary expression bytes:
// status/error agreement, buffer limits, determinism, and session-state
// hygiene (a fuzz input must never save variables or functions).
func FuzzEval(f *testing.F) {
	seeds := []string{
		"2+2", "0xFF & 0x0F", "1/3", "sqrt(2)", "x^2=4",
		"integrate(x^2, 0, 1, x)", "2^100", "2^128", "~0xFF",
		"limit(sin(x)/x, 0, x)", "limit(1/x, 0, x)", "limit(sin(x)/x, x, 0)",
		"2+limit(x^2, 2, x)", "limit(1/x, 0, x, 2)",
		"now", `"now"`, "x=5", "x+y=1", "2*x=4", "x=2x", "2+", "1/0", "  ",
		"2+2\x00", "x\x01=7", "n\x01ow", "co\x01mmand(\"ls\")", "x\x0b=5",
		"integrate(x0,%%%%x)",
		"x$=5", "B$=", "x`=5", "x%=5", "x$()=5", "$=0", "`=0", "%=", "A\r0=", "00=:", "x^2=-1",
		"x=A000 0000000000x=A000 0",
		"|||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||",
		"1,000", "1e3", "sin(90)",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	eng := New()
	f.Fuzz(func(t *testing.T, expr string) {
		ws := NewWorkspace()
		checkDeterministicEval(t, eng, ws, expr, fuzzOptions())
		checkStateHygiene(t, eng, ws)
	})
}

// FuzzEvalWithOptions fuzzes the option space alongside the expression. Valid
// option combinations are evaluated and checked for determinism; invalid ones
// must be rejected with the matching sentinel and StatusInvalidArg.
func FuzzEvalWithOptions(f *testing.F) {
	type seed struct {
		expr                             string
		precision, timeoutMS, base, bits int
		fraction, angle, exact           int
	}
	seeds := []seed{
		{"2+2", 32, 100, 10, 0, 0, 0, 0},
		{"sin(90)", 32, 100, 10, 0, 0, 1, 0},
		{"~0xFF", 32, 100, 16, 64, 0, 0, 0},
		{"1/3", 32, 100, 10, 0, 1, 0, 0},
		{"0.1+0.2", 32, 100, 10, 0, 2, 0, 0},
		{"x=5", 32, 100, 10, 0, 0, 0, 0},
		{"2+2", 0, 100, 10, 0, 0, 0, 0},
		{"2+2", 32, 0, 10, 0, 0, 0, 0},
		{"2+2", 32, 20, 1, 0, 0, 0, 0},
		{"2+2", 32, 20, 10, 5000, 0, 0, 0},
		{"2+2", 32, 100, 10, 0, 9, 0, 0},
		{"2+2", 32, 100, 10, 0, 0, 9, 0},
		{"integrate(1/(1+x^2), 0, 1, x)", 32, 100, 10, 0, 2, 0, 1},
		{"integrate(exp(-x^2), 0, infinity, x)", 32, 100, 10, 0, 2, 0, 1},
		{"sqrt(2)", 32, 100, 10, 0, 0, 0, 1},
	}
	for _, s := range seeds {
		f.Add(s.expr, s.precision, s.timeoutMS, s.base, s.bits, s.fraction, s.angle, s.exact)
	}
	eng := New()
	f.Fuzz(func(t *testing.T, expr string, precision, timeoutMS, base, bits, fraction, angle, exact int) {
		opts := Options{
			Precision: precision,
			TimeoutMS: timeoutMS,
			Base:      base,
			Bits:      bits,
			Fraction:  FractionMode(fraction),
			Angle:     AngleMode(angle),
			Exact:     exact != 0,
		}
		if err := opts.Validate(); err != nil {
			checkInvalidOptions(t, eng, expr, opts, err)
			return
		}
		fuzzValidOptions(t, eng, expr, opts)
	})
}

func checkInvalidOptions(t *testing.T, eng *Engine, expr string, opts Options, want error) {
	t.Helper()
	ws := NewWorkspace()
	res, err := eng.Eval(expr, opts, ws)
	if !errors.Is(err, want) || res.Status != StatusInvalidArg || len(res.Result) != 0 {
		t.Fatalf("Eval(%q, %+v) = status %s err %v, want %v", expr, opts, res.Status, err, want)
	}
}

func boundOptions(o Options) Options {
	if o.Precision > 64 {
		o.Precision = 64
	}
	if o.TimeoutMS > fuzzTimeoutMS {
		o.TimeoutMS = fuzzTimeoutMS
	}
	if o.Bits > 256 {
		o.Bits = 256
	}
	return o
}

func fuzzValidOptions(t *testing.T, eng *Engine, expr string, opts Options) {
	t.Helper()
	ws := NewWorkspace()
	checkDeterministicEval(t, eng, ws, expr, boundOptions(opts))
}

type evalSnapshot struct {
	result, parsed, warning []byte
	status                  Status
	approximate, comparison bool
	err                     error
}

func snapshot(res Result, err error) evalSnapshot {
	return evalSnapshot{
		result:      append([]byte(nil), res.Result...),
		parsed:      append([]byte(nil), res.Parsed...),
		warning:     append([]byte(nil), res.Warning...),
		status:      res.Status,
		approximate: res.Approximate,
		comparison:  res.Comparison,
		err:         err,
	}
}

func sameError(a, b error) bool {
	if a == nil || b == nil {
		return a == b
	}
	return errors.Is(a, b) || errors.Is(b, a)
}

func (s evalSnapshot) equal(o evalSnapshot) bool {
	if s.status != o.status || s.approximate != o.approximate ||
		s.comparison != o.comparison || !sameError(s.err, o.err) {
		return false
	}
	return bytes.Equal(s.result, o.result) &&
		bytes.Equal(s.parsed, o.parsed) &&
		bytes.Equal(s.warning, o.warning)
}

func isTimeout(status Status, err error) bool {
	return status == StatusTimeout || errors.Is(err, ErrTimeout)
}

func compareIfTimeless(t *testing.T, expr string, a, b evalSnapshot) {
	t.Helper()
	if isTimeout(a.status, a.err) || isTimeout(b.status, b.err) {
		return
	}
	if !a.equal(b) {
		t.Fatalf("nondeterministic eval of %q: %+v vs %+v", expr, a, b)
	}
}

func checkDeterministicEval(t *testing.T, eng *Engine, ws *Workspace, expr string, opts Options) {
	t.Helper()
	res1, err1 := eng.Eval(expr, opts, ws)
	checkEvalContract(t, res1, err1)
	first := snapshot(res1, err1)
	res2, err2 := eng.Eval(expr, opts, ws)
	checkEvalContract(t, res2, err2)
	compareIfTimeless(t, expr, first, snapshot(res2, err2))
}

func checkEvalContract(t *testing.T, res Result, err error) {
	t.Helper()
	if msg := evalContractViolation(res, err); msg != "" {
		t.Fatalf("%s: status=%s err=%v result=%q parsed=%q warning=%q",
			msg, res.Status, err, res.Result, res.Parsed, res.Warning)
	}
}

func evalContractViolation(res Result, err error) string {
	if len(res.Result) > MaxResultBytes ||
		len(res.Parsed) > MaxParsedBytes ||
		len(res.Warning) > MaxWarningBytes {
		return "workspace limit exceeded"
	}
	if err == nil {
		return successViolation(res)
	}
	return failureViolation(res, err)
}

func successViolation(res Result) string {
	if res.Status != StatusOK {
		return "nil error with non-OK status"
	}
	if len(res.Result) == 0 {
		return "success with empty result"
	}
	if len(res.Warning) != 0 {
		return "success with non-empty warning"
	}
	if bytes.HasPrefix(res.Parsed, []byte("save(")) {
		return "success evaluated a save() expression"
	}
	return ""
}

func failureViolation(res Result, err error) string {
	if res.Status == StatusOK {
		return "error with OK status"
	}
	if len(res.Result) != 0 || len(res.Parsed) != 0 {
		return "failure leaked result or parsed bytes"
	}
	if !isEngineError(err) {
		return "error is not a documented sentinel"
	}
	return ""
}

func isEngineError(err error) bool {
	return errors.Is(err, ErrSyntax) || errors.Is(err, ErrBlocked) ||
		errors.Is(err, ErrTooLarge) || errors.Is(err, ErrTimeout) ||
		errors.Is(err, ErrBackend) || errors.Is(err, ErrInvalidArg)
}

func checkStateHygiene(t *testing.T, eng *Engine, ws *Workspace) {
	t.Helper()
	expectEvalResult(t, eng, ws, "x+0", "x")
	expectEvalResult(t, eng, ws, "f(3)", "3*'f'")
	expectEvalResult(t, eng, ws, "2+2", "4")
}

func expectEvalResult(t *testing.T, eng *Engine, ws *Workspace, expr, want string) {
	t.Helper()
	// State-hygiene probes use the normal timeout so CPU contention during
	// fuzzing cannot turn them into spurious timeout failures.
	res, err := eng.Eval(expr, DefaultOptions(), ws)
	if err != nil || string(res.Result) != want {
		t.Fatalf("state leak: Eval(%q) = %q (err %v), want %q", expr, res.Result, err, want)
	}
}

// FuzzPolicy checks the allocation-free policy scanner never panics and keeps
// its error/warning pair consistent across arbitrary bytes.
func FuzzPolicy(f *testing.F) {
	seeds := []string{
		"2+2", "now", `"now"`, "'now'", "RAND()", "randbetween(1,5)",
		"x=5", "x := 5", "f()=5", "x^2=4", "solve(x=5, x)",
		"2+2\x00", "  ", "x+y=1", "A=[1,2]",
		"x\x01=7", "n\x01ow", "x$=5", "x%=5", "B$=", "2*x=4", "x=2x",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, expr string) {
		ws := NewWorkspace()
		err := checkPolicy(expr, ws)
		checkPolicyContract(t, expr, err, ws.warningBytes())
	})
}

func checkPolicyContract(t *testing.T, expr string, err error, warning []byte) {
	t.Helper()
	if len(warning) > MaxWarningBytes {
		t.Fatalf("policy warning exceeds limit for %q", expr)
	}
	if err == nil {
		if len(warning) != 0 {
			t.Fatalf("policy accepted %q but wrote warning %q", expr, warning)
		}
		return
	}
	if !errors.Is(err, ErrBlocked) || len(warning) == 0 {
		t.Fatalf("policy rejected %q with err=%v warning=%q", expr, err, warning)
	}
}
