// SPDX-License-Identifier: GPL-3.0-or-later

package calc

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

type evalCase struct {
	name        string
	expr        string
	tweak       func(*Options)
	result      string
	parsed      string
	approximate bool
	comparison  bool
}

func withBase(base int) func(*Options) {
	return func(o *Options) { o.Base = base }
}

func withBits(base, bits int) func(*Options) {
	return func(o *Options) {
		o.Base = base
		o.Bits = bits
	}
}

func withFraction(mode FractionMode) func(*Options) {
	return func(o *Options) { o.Fraction = mode }
}

func withAngle(mode AngleMode) func(*Options) {
	return func(o *Options) { o.Angle = mode }
}

func withPrecision(digits int) func(*Options) {
	return func(o *Options) { o.Precision = digits }
}

func withExact(o *Options) {
	o.Exact = true
}

func withExactRational(o *Options) {
	o.Exact = true
	o.Fraction = FractionRational
}

func checkEvalResult(t *testing.T, tc evalCase, res Result) {
	t.Helper()
	if got := string(res.Result); got != tc.result {
		t.Errorf("result = %q, want %q", got, tc.result)
	}
	if tc.parsed != "" && string(res.Parsed) != tc.parsed {
		t.Errorf("parsed = %q, want %q", res.Parsed, tc.parsed)
	}
	if res.Approximate != tc.approximate {
		t.Errorf("approximate = %v, want %v", res.Approximate, tc.approximate)
	}
	if res.Comparison != tc.comparison {
		t.Errorf("comparison = %v, want %v", res.Comparison, tc.comparison)
	}
}

func runEvalCases(t *testing.T, cases []evalCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := DefaultOptions()
			if tc.tweak != nil {
				tc.tweak(&opts)
			}
			ws := NewWorkspace()
			res, err := New().Eval(tc.expr, opts, ws)
			if err != nil {
				t.Fatalf("Eval(%q): %v (status %s, warning %q)", tc.expr, err, res.Status, res.Warning)
			}
			checkEvalResult(t, tc, res)
		})
	}
}

func TestBackendVersion(t *testing.T) {
	version := BackendVersion()
	if version == "" || strings.Count(version, ".") != 2 {
		t.Fatalf("BackendVersion() = %q, want major.minor.patch", version)
	}
}

func TestEvalArithmetic(t *testing.T) {
	runEvalCases(t, []evalCase{
		{name: "addition", expr: "2+2", result: "4", parsed: "2 + 2"},
		{name: "exact big integer", expr: "2^100", result: "1267650600228229401496703205376", parsed: "2^100"},
		{name: "exact integer beyond precision", expr: "2^128", result: "340282366920938463463374607431768211456", parsed: "2^128"},
		{name: "exact factorial beyond precision", expr: "factorial(50)", result: "30414093201713378043612608166064768844377641568960512000000000000"},
		{name: "exact long literal", expr: "123456789012345678901234567890123456", result: "123456789012345678901234567890123456"},
		{name: "exact negative integer beyond precision", expr: "-2^128", result: "-340282366920938463463374607431768211456", parsed: "-(2^128)"},
		{name: "fraction auto", expr: "1/3", result: "1/3", parsed: "1 / 3"},
		{name: "decimal fraction", expr: "1/3", tweak: withFraction(FractionDecimal), result: "0.33333333333333333333333333333333", approximate: true},
		{name: "rational fraction", expr: "0.1+0.2", tweak: withFraction(FractionRational), result: "3/10", parsed: "0.1 + 0.2"},
		{name: "complex square root", expr: "sqrt(-1)", result: "i", parsed: "sqrt(-1)"},
		{name: "complex square", expr: "(1+i)^2", result: "2*i", parsed: "(1 + i)^2"},
		{name: "factorial", expr: "5!", result: "120", parsed: "factorial(5)"},
		{name: "irrational approximation", expr: "sqrt(2)", result: "1.4142135623730950488016887242097", parsed: "sqrt(2)", approximate: true},
		{name: "pi precision 10", expr: "pi", tweak: withPrecision(10), result: "3.141592654", parsed: "pi", approximate: true},
		{name: "decimal precision still applies", expr: "1.23456789", tweak: withPrecision(5), result: "1.2346", approximate: true},
		{name: "integer precision ignored", expr: "123456789", tweak: withPrecision(5), result: "123456789"},
		{name: "gcd", expr: "gcd(48, 18)", result: "6", parsed: "gcd(48, 18)"},
		{name: "prime test", expr: "isprime(97)", result: "1", parsed: "isprime(97)"},
		{name: "comparison", expr: "2 < 3", result: "1", parsed: "2 < 3"},
		{name: "symbolic equation", expr: "x^2=4", result: "x=2||x=-2", parsed: "(x^2) = 4", comparison: true},
		{name: "symbolic sum", expr: "x+1", result: "x+1", parsed: "x + 1"},
		{name: "implicit multiplication", expr: "2x", result: "2*x", parsed: "2 * x"},
		{name: "mean", expr: "mean(1,2,3,4)", result: "2.5"},
		{name: "equation in solve", expr: "solve(x=5, x)", result: "5", parsed: "solve(x = 5)"},
	})
}

func TestAllowedEquations(t *testing.T) {
	runEvalCases(t, []evalCase{
		{name: "product lhs", expr: "2*x=4", result: "x=2", parsed: "(2 * x) = 4", comparison: true},
		{name: "implicit product lhs", expr: "2x=4", result: "x=2", parsed: "(2 * x) = 4", comparison: true},
		{name: "sum lhs", expr: "x+y=1", result: "x=1-y", parsed: "(x + y) = 1", comparison: true},
		{name: "product of unknowns", expr: "x*y=6", result: "x=6/y&&y!=0", parsed: "(x * y) = 6", comparison: true},
		{name: "self-referential", expr: "x=2x", result: "x=0", parsed: "x = (2 * x)", comparison: true},
		{name: "shifted", expr: "x+1=2", result: "x=1", parsed: "(x + 1) = 2", comparison: true},
		{name: "rational", expr: "x/(x-1)=2", result: "x=2", parsed: "(x / (x - 1)) = 2", comparison: true},
		{name: "nonlinear", expr: "x=sin(x)", result: "x-sin(x)=0", parsed: "x = sin(x radians)", comparison: true},
		{name: "unary plus", expr: "+x=5", result: "x=5", parsed: "x = 5", comparison: true},
		{name: "unary minus", expr: "-x=5", result: "x=-5", parsed: "(-x) = 5", comparison: true},
		{name: "parenthesized", expr: "(x=5)", result: "x=5", parsed: "x = 5", comparison: true},
		{name: "percent equation", expr: "x %= 5", result: "x=500", parsed: "(x * percent) = 5", comparison: true},
	})
}

func TestEvalBitwise(t *testing.T) {
	runEvalCases(t, []evalCase{
		{name: "and", expr: "0xFF & 0x0F", result: "15", parsed: "255 & 15"},
		{name: "xor", expr: "0b1010 xor 0b0110", result: "12"},
		{name: "not is arbitrary precision", expr: "~0xFF", result: "-256"},
		{name: "left shift", expr: "10 << 3", result: "80"},
		{name: "right shift", expr: "0xFFFF >> 4", result: "4095"},
		{name: "popcount", expr: "popCount(0xFF)", result: "8"},
		{name: "masked negative", expr: "(-1) & 0xFF", result: "255"},
		{name: "unsigned 64-bit add", expr: "0xFFFFFFFFFFFFFFFF + 1", result: "18446744073709551616"},
		{name: "hex prefix", expr: "255", tweak: withBase(16), result: "0xff"},
		{name: "octal prefix", expr: "255", tweak: withBase(8), result: "0377"},
		{name: "binary width", expr: "255", tweak: withBits(2, 8), result: "1111 1111"},
		{name: "hex width", expr: "255", tweak: withBits(16, 64), result: "0x00000000000000ff"},
		{name: "hex twos complement", expr: "~0xFF", tweak: withBits(16, 64), result: "0xffffffffffffff00"},
	})
}

func TestEvalCalculusAndAlgebra(t *testing.T) {
	runEvalCases(t, []evalCase{
		{name: "definite integral", expr: "integrate(x^2, 0, 1, x)", result: "1/3", parsed: "integrate(x^2, 0, 1)"},
		{name: "derivative", expr: "diff(sin(x), x)", result: "cos(x)"},
		{name: "sum", expr: "sum(x, 1, 10)", result: "55"},
		{name: "product", expr: "product(x, 1, 5)", result: "120"},
		{name: "factor", expr: "factor(x^2-1)", result: "[x+1 x-1]"},
		{name: "expand prefix", expr: "expand (x+1)^3", result: "x^3+3*x^2+3*x+1", parsed: "(x + 1)^3"},
		{name: "solve quadratic", expr: "solve(x^2=4, x)", result: "[2 -2]"},
		{name: "determinant", expr: "det([[1,2],[3,4]])", result: "-2"},
		{name: "matrix inverse", expr: "inv([[1,2],[3,4]])", result: "[-2 1;1.5 -0.5]"},
		{name: "max", expr: "max(3,7)", result: "7"},
		{name: "limit", expr: "limit(sin(x)/x, 0, x)", result: "1"},
		{name: "limit rational", expr: "limit((x^2-1)/(x-1), 1, x)", result: "2"},
		{name: "limit left", expr: "limit(1/x, 0, x, -1)", result: "-infinity"},
		{name: "limit right", expr: "limit(1/x, 0, x, 1)", result: "+infinity"},
		{name: "limit square", expr: "limit(1/x^2, 0, x)", result: "+infinity"},
		{name: "limit nested", expr: "2+limit(x^2, 2, x)", result: "6"},
		{name: "limit uppercase", expr: "LIMIT(sin(x)/x, 0, x)", result: "1"},
		{name: "limit e", expr: "limit((1+1/x)^x, infinity, x)", result: "2.7182818284590452353602874713527", approximate: true},
		{name: "indefinite rational integral", expr: "integrate(1/(1+x^2), x)", tweak: withFraction(FractionRational), result: "1.5707963267948966192313216916398+arctan(x)", approximate: true},
	})
}

func TestExactMode(t *testing.T) {
	runEvalCases(t, []evalCase{
		{name: "exact integral", expr: "integrate(1/(1+x^2), 0, 1, x)", tweak: withExactRational, result: "pi/4"},
		{name: "exact gaussian integral", expr: "integrate(exp(-x^2), 0, infinity, x)", tweak: withExactRational, result: "sqrt(pi)/2"},
		{name: "exact indefinite integral", expr: "integrate(1/(1+x^2), x)", tweak: withExactRational, result: "pi/2+arctan(x)"},
		{name: "exact radical", expr: "sqrt(2)", tweak: withExact, result: "sqrt(2)"},
		{name: "exact pi", expr: "pi", tweak: withExact, result: "pi"},
		{name: "exact big integer", expr: "2^128", tweak: withExact, result: "340282366920938463463374607431768211456"},
	})
}

func TestEvalAngleModes(t *testing.T) {
	runEvalCases(t, []evalCase{
		{name: "radians", expr: "sin(pi/2)", tweak: withAngle(AngleRadians), result: "1"},
		{name: "degrees", expr: "sin(90)", tweak: withAngle(AngleDegrees), result: "1", parsed: "sin(90 degrees)"},
		{name: "gradians", expr: "sin(100)", tweak: withAngle(AngleGradians), result: "1", parsed: "sin(100 gradians)"},
		{name: "radian inverse trig", expr: "atan(1)", tweak: withAngle(AngleRadians), result: "0.78539816339744830961566084581988", approximate: true},
	})
}

func expectEvalError(t *testing.T, expr string, opts Options, wantErr error, wantStatus Status, wantSubstr string) {
	t.Helper()
	ws := NewWorkspace()
	res, err := New().Eval(expr, opts, ws)
	if !errors.Is(err, wantErr) {
		t.Fatalf("Eval(%q) error = %v, want %v (status %s)", expr, err, wantErr, res.Status)
	}
	if res.Status != wantStatus {
		t.Errorf("Eval(%q) status = %s, want %s", expr, res.Status, wantStatus)
	}
	if wantSubstr != "" && !strings.Contains(string(res.Warning), wantSubstr) {
		t.Errorf("Eval(%q) warning = %q, want substring %q", expr, res.Warning, wantSubstr)
	}
}

func TestEvalErrors(t *testing.T) {
	opts := DefaultOptions()
	expectEvalError(t, "2+", opts, ErrSyntax, StatusSyntax, "Misplaced operator")
	expectEvalError(t, "1/0", opts, ErrSyntax, StatusSyntax, "Division by zero")
	expectEvalError(t, "sin(", opts, ErrSyntax, StatusSyntax, "sin()")
	expectEvalError(t, "# comment", opts, ErrSyntax, StatusSyntax, "no result")
	expectEvalError(t, "   ", opts, ErrSyntax, StatusSyntax, "")
	expectEvalError(t, "2+2\x00", opts, ErrBlocked, StatusBlocked, "NUL")
	expectEvalError(t, "x^2=-1", opts, ErrSyntax, StatusSyntax, "no real solution")
	expectEvalError(t, "x^2+1=0", opts, ErrSyntax, StatusSyntax, "no real solution")
	expectEvalError(t, "x^2=-4", opts, ErrSyntax, StatusSyntax, "no real solution")
	expectEvalError(t, "sin(x)=2", opts, ErrSyntax, StatusSyntax, "no real solution")
	expectEvalError(t, "abs(x)=-1", opts, ErrSyntax, StatusSyntax, "no real solution")
	expectEvalError(t, "x=x+1", opts, ErrSyntax, StatusSyntax, "no real solution")
	expectEvalError(t, "x+1=x+1", opts, ErrSyntax, StatusSyntax, "true for all real values")
	expectEvalError(t, "x=(x)", opts, ErrSyntax, StatusSyntax, "true for all real values")
	expectEvalError(t, "x^2=-1==0", opts, ErrSyntax, StatusSyntax, "no real solution")
	expectEvalError(t, "limit(1/x, 0, x)", opts, ErrSyntax, StatusSyntax, "Unable to find limit")
	expectEvalError(t, "limit(1/x, 0, x, 0)", opts, ErrSyntax, StatusSyntax, "Unable to find limit")
	expectEvalError(t, "limit(sin(x)/x, x, 0)", opts, ErrSyntax, StatusSyntax, "Variable")
	expectEvalError(t, "limit((x^2-1)/(x-1), x, 1)", opts, ErrSyntax, StatusSyntax, "Variable")
	expectEvalError(t, "limit(1/x, 0, x, 2)", opts, ErrSyntax, StatusSyntax, "Direction")
	expectEvalError(t, strings.Repeat("[", MaxNestingDepth+1)+"1", opts, ErrTooLarge, StatusTooLarge, "nesting")
	expectEvalError(t, strings.Repeat("(", MaxNestingDepth+1)+"1"+strings.Repeat(")", MaxNestingDepth+1), opts, ErrTooLarge, StatusTooLarge, "nesting")
	expectEvalError(t, strings.Repeat("|", MaxOperatorRun+1), opts, ErrTooLarge, StatusTooLarge, "operator run")
	expectEvalError(t, strings.Repeat("1", MaxExpressionBytes+1), opts, ErrTooLarge, StatusTooLarge, "8192")
}

func TestMaxNestingAllowed(t *testing.T) {
	expr := strings.Repeat("(", MaxNestingDepth) + "1" + strings.Repeat(")", MaxNestingDepth)
	runEvalCases(t, []evalCase{{name: "at limit", expr: expr, result: "1"}})
}

func TestResultTooLarge(t *testing.T) {
	opts := DefaultOptions()
	opts.Base = 16
	opts.TimeoutMS = 5000
	expectEvalError(t, "2^300000", opts, ErrTooLarge, StatusTooLarge, "output buffer")
}

func TestNilWorkspace(t *testing.T) {
	res, err := New().Eval("2+2", DefaultOptions(), nil)
	if !errors.Is(err, ErrNilWorkspace) || res.Status != StatusInvalidArg {
		t.Fatalf("nil workspace: err=%v status=%s", err, res.Status)
	}
}

func TestInvalidOptionsRejectedByEval(t *testing.T) {
	opts := DefaultOptions()
	opts.Precision = 0
	ws := NewWorkspace()
	res, err := New().Eval("2+2", opts, ws)
	if !errors.Is(err, ErrInvalidPrecision) || res.Status != StatusInvalidArg {
		t.Fatalf("Eval with invalid options: err=%v status=%s", err, res.Status)
	}
}

func TestTimeout(t *testing.T) {
	eng := New()
	ws := NewWorkspace()
	opts := DefaultOptions()
	opts.TimeoutMS = 25
	res, err := eng.Eval("sum(1/x^2, 1, 100000, x)", opts, ws)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("timeout error = %v, want %v", err, ErrTimeout)
	}
	if res.Status != StatusTimeout {
		t.Errorf("status = %s, want %s", res.Status, StatusTimeout)
	}
	if len(res.Result) != 0 {
		t.Errorf("partial result leaked: %q", res.Result)
	}
	if !strings.Contains(string(res.Warning), "timed out") {
		t.Errorf("warning = %q, want timeout message", res.Warning)
	}
	after, err := eng.Eval("2+2", DefaultOptions(), ws)
	if err != nil || string(after.Result) != "4" {
		t.Errorf("eval after timeout: result=%q err=%v", after.Result, err)
	}
}

func TestBlockedExpressions(t *testing.T) {
	blocked := []struct {
		expr     string
		contains string
	}{
		{"rand()", "rand"},
		{"RAND()", "rand"},
		{"randbetween(1,5)", "randbetween"},
		{"random()", "random"},
		{"montecarlo(0, 1, sin(x), x)", "montecarlo"},
		{"now", "now"},
		{`"now"`, "now"},
		{"today", "today"},
		{"tomorrow", "tomorrow"},
		{"yesterday", "yesterday"},
		{"uptime", "uptime"},
		{"time()", "time"},
		{"timestamp", "timestamp"},
		{"date(2026,1,1)", "date"},
		{"datetime(2026,1,1,0,0,0)", "datetime"},
		{"unix2date(0)", "unix2date"},
		{"addDays(1,1)", "adddays"},
		{"lunarphase()", "lunarphase"},
		{"nextlunarphase()", "nextlunarphase"},
		{"ans", "ans"},
		{"ans1", "ans1"},
		{"answer", "answer"},
		{`save(5,"a")`, "save"},
		{`load("x")`, "load"},
		{`export("x")`, "export"},
		{"plot(sin(x), 0, 1)", "plot"},
		{"stack", "stack"},
		{"register(1)", "register"},
		{`command("ls")`, "command"},
		{"x=5", "assignment"},
		{"x = 5", "assignment"},
		{"x==5", "assignment"},
		{"x := 5", "assignment"},
		{"A=[1,2]", "assignment"},
		{"f()=5", "assignment"},
		{"x=5; 2+2", "assignment"},
		{"2+2; x=5", "assignment"},
		{"a=b", "assignment"},
		{"y=x^2", "assignment"},
		{"x=y", "assignment"},
		{"x=2X", "assignment"},
		{"X=2X", "assignment"},
		{"x=sin(X)", "assignment"},
		{`x="x"`, "assignment"},
		{"x=5 # x", "assignment"},
		{"x=5, 2", "assignment"},
		{"x=xy", "assignment"},
		{"n=5", "assignment"},
		{"x$=5", "assignment"},
		{"B$=", "assignment"},
		{"x`=5", "assignment"},
		{"x%=5", "assignment"},
		{"x%=2x", "assignment"},
		{"x% =5", "assignment"},
		{"$=0", "assignment"},
		{"$x=5", "assignment"},
		{"$$=1", "assignment"},
		{"`=0", "assignment"},
		{"x$()=5", "assignment"},
		{"now%", "now"},
		{"%now", "now"},
		{"%now%", "now"},
		{"x%now", "now"},
		{"%aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa%now", "now"},
		{"%=", "assignment"},
		{"%%=0", "assignment"},
		{"% = 1", "assignment"},
		{"%5=1", "assignment"},
		{"%x=1", "assignment"},
		{"A\r0=", "assignment"},
		{"00=:", "assignment"},
		{"2+2=:1", "assignment"},
		{"1==:2", "assignment"},
		{"x=A000 0000000000x=A000 0", "assignment"},
		{"x=2x=3", "assignment"},
		{"2+2\x01", "control"},
		{"x\x01=7", "control"},
		{"n\x01ow", "control"},
		{`co` + "\x01" + `mmand("ls")`, "control"},
		{"x\x0b=5", "control"},
		{"f\x0b()=5", "control"},
		{"2+2\x7f", "control"},
	}
	opts := DefaultOptions()
	for _, tc := range blocked {
		t.Run(tc.expr, func(t *testing.T) {
			expectEvalError(t, tc.expr, opts, ErrBlocked, StatusBlocked, tc.contains)
		})
	}
}

func TestBlockedStateDoesNotLeak(t *testing.T) {
	eng := New()
	ws := NewWorkspace()
	opts := DefaultOptions()
	attempts := []string{"x=5", `save(5,"q")`, "x\x01=7", "x\x0b=5", "x$=5", `sa` + "\x01" + `ve(9,"q")`}
	for _, expr := range attempts {
		if _, err := eng.Eval(expr, opts, ws); !errors.Is(err, ErrBlocked) {
			t.Fatalf("Eval(%q): err = %v, want ErrBlocked", expr, err)
		}
	}
	for _, expr := range []string{"q", "x+0", "x$+0"} {
		res, err := eng.Eval(expr, opts, ws)
		if err != nil {
			t.Fatalf("Eval(%q): %v", expr, err)
		}
		if string(res.Result) == "5" || string(res.Result) == "9" {
			t.Fatalf("blocked expression leaked state: %s = %q", expr, res.Result)
		}
	}
}

func TestDeterministicRepeats(t *testing.T) {
	eng := New()
	ws := NewWorkspace()
	opts := DefaultOptions()
	first, err := eng.Eval("0xDEADBEEF xor 0xCAFEBABE", opts, ws)
	if err != nil {
		t.Fatalf("first eval: %v", err)
	}
	want := string(first.Result)
	for i := range 5 {
		got, evalErr := eng.Eval("0xDEADBEEF xor 0xCAFEBABE", opts, ws)
		if evalErr != nil || string(got.Result) != want {
			t.Fatalf("repeat %d: result=%q err=%v, want %q", i, got.Result, evalErr, want)
		}
	}
}

func TestWarningConsistencyRepeats(t *testing.T) {
	eng := New()
	ws := NewWorkspace()
	opts := DefaultOptions()
	for i := range 3 {
		res, err := eng.Eval("integrate(x0,%%%%x)", opts, ws)
		if !errors.Is(err, ErrSyntax) || res.Status != StatusSyntax {
			t.Fatalf("repeat %d: status=%s err=%v, want ErrSyntax", i, res.Status, err)
		}
		if !strings.Contains(string(res.Warning), "Misplaced operator") {
			t.Fatalf("repeat %d: warning=%q, want misplaced operator", i, res.Warning)
		}
	}
}

func TestOptionsValidate(t *testing.T) {
	cases := []struct {
		name  string
		tweak func(*Options)
		want  error
	}{
		{name: "valid defaults", want: nil},
		{name: "precision low", tweak: func(o *Options) { o.Precision = 0 }, want: ErrInvalidPrecision},
		{name: "precision high", tweak: func(o *Options) { o.Precision = MaxPrecision + 1 }, want: ErrInvalidPrecision},
		{name: "timeout low", tweak: func(o *Options) { o.TimeoutMS = 0 }, want: ErrInvalidTimeout},
		{name: "timeout high", tweak: func(o *Options) { o.TimeoutMS = MaxTimeoutMS + 1 }, want: ErrInvalidTimeout},
		{name: "base low", tweak: func(o *Options) { o.Base = 1 }, want: ErrInvalidBase},
		{name: "base high", tweak: func(o *Options) { o.Base = 37 }, want: ErrInvalidBase},
		{name: "bits negative", tweak: func(o *Options) { o.Bits = -1 }, want: ErrInvalidBits},
		{name: "bits high", tweak: func(o *Options) { o.Bits = MaxBits + 1 }, want: ErrInvalidBits},
		{name: "fraction invalid", tweak: func(o *Options) { o.Fraction = 3 }, want: ErrInvalidFraction},
		{name: "angle invalid", tweak: func(o *Options) { o.Angle = 3 }, want: ErrInvalidAngle},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := DefaultOptions()
			if tc.tweak != nil {
				tc.tweak(&opts)
			}
			if err := opts.Validate(); !errors.Is(err, tc.want) {
				t.Fatalf("Validate() = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestParseFraction(t *testing.T) {
	fractions := []struct {
		in   string
		want FractionMode
		ok   bool
	}{
		{"auto", FractionAuto, true},
		{"decimal", FractionDecimal, true},
		{"rational", FractionRational, true},
		{"fraction", FractionAuto, false},
	}
	for _, tc := range fractions {
		got, ok := ParseFraction(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseFraction(%q) = (%v, %v), want (%v, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestParseAngle(t *testing.T) {
	angles := []struct {
		in   string
		want AngleMode
		ok   bool
	}{
		{"rad", AngleRadians, true},
		{"deg", AngleDegrees, true},
		{"grad", AngleGradians, true},
		{"radians", AngleRadians, false},
	}
	for _, tc := range angles {
		got, ok := ParseAngle(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseAngle(%q) = (%v, %v), want (%v, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestOptionStrings(t *testing.T) {
	if FractionAuto.String() != "auto" || FractionDecimal.String() != "decimal" ||
		FractionRational.String() != "rational" || FractionMode(9).String() != "unknown" {
		t.Errorf("unexpected FractionMode strings")
	}
	if AngleRadians.String() != "rad" || AngleDegrees.String() != "deg" ||
		AngleGradians.String() != "grad" || AngleMode(9).String() != "unknown" {
		t.Errorf("unexpected AngleMode strings")
	}
}

func TestStatusStringsAndErrors(t *testing.T) {
	cases := []struct {
		status Status
		name   string
		err    error
	}{
		{StatusOK, "ok", nil},
		{StatusSyntax, "syntax_error", ErrSyntax},
		{StatusTimeout, "timeout", ErrTimeout},
		{StatusBackend, "backend_error", ErrBackend},
		{StatusTooLarge, "limit_exceeded", ErrTooLarge},
		{StatusInvalidArg, "invalid_argument", ErrInvalidArg},
		{StatusInit, "init_error", ErrBackend},
		{StatusBlocked, "blocked_expression", ErrBlocked},
		{Status(99), "unknown", ErrBackend},
	}
	for _, tc := range cases {
		if got := tc.status.String(); got != tc.name {
			t.Errorf("Status(%d).String() = %q, want %q", tc.status, got, tc.name)
		}
		if err := errorForStatus(tc.status); !errors.Is(err, tc.err) {
			t.Errorf("errorForStatus(%s) = %v, want %v", tc.status, err, tc.err)
		}
	}
}

func TestZeroAllocs(t *testing.T) {
	eng := New()
	ws := NewWorkspace()
	opts := DefaultOptions()
	const expr = "0xDEADBEEF xor 0xCAFEBABE"
	var (
		res Result
		err error
	)
	res, err = eng.Eval(expr, opts, ws)
	if err != nil || string(res.Result) != "340984913" {
		t.Fatalf("warmup: result=%q err=%v", res.Result, err)
	}
	allocs := testing.AllocsPerRun(200, func() {
		res, err = eng.Eval(expr, opts, ws)
	})
	if err != nil || string(res.Result) != "340984913" {
		t.Fatalf("measured eval: result=%q err=%v", res.Result, err)
	}
	if allocs != 0 {
		t.Fatalf("Engine.Eval allocated %v times per call, want 0", allocs)
	}
}

func BenchmarkEval(b *testing.B) {
	eng := New()
	ws := NewWorkspace()
	opts := DefaultOptions()
	const expr = "0xDEADBEEF xor 0xCAFEBABE"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := eng.Eval(expr, opts, ws); err != nil {
			b.Fatal(err)
		}
	}
}

func concurrentCase(index int) (expr, want string) {
	switch index {
	case 0:
		return "2+2", "4"
	case 1:
		return "0xFF & 0x0F", "15"
	default:
		return "integrate(x^2, 0, 1, x)", "1/3"
	}
}

func runWorker(eng *Engine, worker, iterations int, opts Options) error {
	ws := NewWorkspace()
	for i := range iterations {
		expr, want := concurrentCase((worker + i) % 3)
		res, err := eng.Eval(expr, opts, ws)
		if err != nil {
			return fmt.Errorf("worker %d expr %q: %w", worker, expr, err)
		}
		if string(res.Result) != want {
			return fmt.Errorf("worker %d expr %q: got %q, want %q", worker, expr, res.Result, want)
		}
	}
	return nil
}

func TestConcurrentEval(t *testing.T) {
	const (
		workers    = 8
		iterations = 25
	)
	eng := New()
	opts := DefaultOptions()
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := range workers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			if err := runWorker(eng, worker, iterations, opts); err != nil {
				errs <- err
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
