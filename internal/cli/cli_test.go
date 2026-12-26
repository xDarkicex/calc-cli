// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/xDarkicex/calc-cli/calc"
)

func runCLI(t *testing.T, args []string, stdin string) (code int, stdout, stderr string) {
	t.Helper()
	var outBuf, errBuf bytes.Buffer
	code = Run(args, strings.NewReader(stdin), &outBuf, &errBuf)
	return code, outBuf.String(), errBuf.String()
}

func decodeSuccess(t *testing.T, out string) successResponse {
	t.Helper()
	var resp successResponse
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode success %q: %v", out, err)
	}
	if !resp.OK {
		t.Fatalf("expected ok=true, got %s", out)
	}
	return resp
}

func decodeFailure(t *testing.T, out string) failureResponse {
	t.Helper()
	var resp failureResponse
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode failure %q: %v", out, err)
	}
	if resp.OK {
		t.Fatalf("expected ok=false, got %s", out)
	}
	return resp
}

func checkJSONFailure(t *testing.T, exit int, stdout string, wantExit int, wantCode, wantSubstr string) failureResponse {
	t.Helper()
	resp := decodeFailure(t, stdout)
	if exit != wantExit {
		t.Errorf("exit code = %d, want %d", exit, wantExit)
	}
	if resp.ExitCode != wantExit {
		t.Errorf("JSON exit_code = %d, want %d", resp.ExitCode, wantExit)
	}
	if resp.Error.Code != wantCode {
		t.Errorf("error code = %q, want %q", resp.Error.Code, wantCode)
	}
	if wantSubstr != "" && !strings.Contains(resp.Error.Message, wantSubstr) {
		t.Errorf("error message = %q, want substring %q", resp.Error.Message, wantSubstr)
	}
	return resp
}

func TestRunEvalExactJSON(t *testing.T) {
	exit, stdout, stderr := runCLI(t, []string{"2+2"}, "")
	want := `{"ok":true,"expression":"2+2","result":"4","parsed":"2 + 2","approximate":false,"comparison":false,"precision":32,"base":10,"bits":0,"fraction":"auto","angle":"rad"}` + "\n"
	if exit != ExitOK || stdout != want || stderr != "" {
		t.Fatalf("exit=%d stdout=%q stderr=%q, want exit=0 stdout=%q", exit, stdout, stderr, want)
	}
}

func TestRunEvalErrorJSON(t *testing.T) {
	exit, stdout, stderr := runCLI(t, []string{"now"}, "")
	want := `{"ok":false,"expression":"now","error":{"code":"blocked_expression","message":"blocked: nondeterministic or stateful construct \"now\" is disabled"},"exit_code":1}` + "\n"
	if exit != ExitEval || stdout != want || stderr != "" {
		t.Fatalf("exit=%d stdout=%q stderr=%q, want exit=1 stdout=%q", exit, stdout, stderr, want)
	}
}

func TestRunEvalNoHTMLEscaping(t *testing.T) {
	exit, stdout, _ := runCLI(t, []string{"0xFF & 0x0F"}, "")
	if exit != ExitOK {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if !strings.Contains(stdout, `"expression":"0xFF & 0x0F"`) {
		t.Errorf("expression was HTML-escaped: %s", stdout)
	}
	resp := decodeSuccess(t, stdout)
	if resp.Result != "15" {
		t.Errorf("result = %q, want 15", resp.Result)
	}
}

type evalJSONCase struct {
	name        string
	args        []string
	wantResult  string
	wantExpr    string
	wantOpts    string
	approximate bool
	wantCompare bool
	wantExact   bool
}

func checkEvalJSON(t *testing.T, tc evalJSONCase, resp successResponse) {
	t.Helper()
	if resp.Result != tc.wantResult {
		t.Errorf("result = %q, want %q", resp.Result, tc.wantResult)
	}
	if resp.Expression != tc.wantExpr {
		t.Errorf("expression = %q, want %q", resp.Expression, tc.wantExpr)
	}
	if tc.approximate != resp.Approximate {
		t.Errorf("approximate = %v, want %v", resp.Approximate, tc.approximate)
	}
	if tc.wantCompare != resp.Comparison {
		t.Errorf("comparison = %v, want %v", resp.Comparison, tc.wantCompare)
	}
	if tc.wantExact != resp.Exact {
		t.Errorf("exact = %v, want %v", resp.Exact, tc.wantExact)
	}
}

func optsString(resp successResponse) string {
	return strings.Join([]string{
		resp.Fraction,
		resp.Angle,
		strconv.Itoa(resp.Base),
		strconv.Itoa(resp.Bits),
		strconv.Itoa(resp.Precision),
	}, "/")
}

func TestRunEvalJSONFlags(t *testing.T) {
	cases := []evalJSONCase{
		{name: "explicit eval", args: []string{"eval", "2+2"}, wantResult: "4", wantExpr: "2+2", wantOpts: "auto/rad/10/0/32"},
		{name: "joined positional", args: []string{"2", "+", "2"}, wantResult: "4", wantExpr: "2 + 2", wantOpts: "auto/rad/10/0/32"},
		{name: "base before", args: []string{"--base", "16", "255"}, wantResult: "0xff", wantExpr: "255", wantOpts: "auto/rad/16/0/32"},
		{name: "base after", args: []string{"255", "--base", "16"}, wantResult: "0xff", wantExpr: "255", wantOpts: "auto/rad/16/0/32"},
		{name: "equals flags", args: []string{"--base=16", "--bits=64", "~0xFF"}, wantResult: "0xffffffffffffff00", wantExpr: "~0xFF", wantOpts: "auto/rad/16/64/32"},
		{name: "bits after expression", args: []string{"~0xFF", "--base", "16", "--bits", "64"}, wantResult: "0xffffffffffffff00", wantExpr: "~0xFF", wantOpts: "auto/rad/16/64/32"},
		{name: "rational", args: []string{"--fraction", "rational", "0.1+0.2"}, wantResult: "3/10", wantExpr: "0.1+0.2", wantOpts: "rational/rad/10/0/32"},
		{name: "decimal", args: []string{"--fraction=decimal", "1/3"}, wantResult: "0.33333333333333333333333333333333", wantExpr: "1/3", wantOpts: "decimal/rad/10/0/32", approximate: true},
		{name: "degrees", args: []string{"--angle", "deg", "sin(90)"}, wantResult: "1", wantExpr: "sin(90)", wantOpts: "auto/deg/10/0/32"},
		{name: "degrees after", args: []string{"sin(90)", "--angle", "deg"}, wantResult: "1", wantExpr: "sin(90)", wantOpts: "auto/deg/10/0/32"},
		{name: "precision", args: []string{"--precision", "10", "pi"}, wantResult: "3.141592654", wantExpr: "pi", wantOpts: "auto/rad/10/0/10", approximate: true},
		{name: "binary width", args: []string{"--base", "2", "--bits", "8", "255"}, wantResult: "1111 1111", wantExpr: "255", wantOpts: "auto/rad/2/8/32"},
		{name: "negative with terminator", args: []string{"--", "-5+3"}, wantResult: "-2", wantExpr: "-5+3", wantOpts: "auto/rad/10/0/32"},
		{name: "negative without terminator", args: []string{"-5+3"}, wantResult: "-2", wantExpr: "-5+3", wantOpts: "auto/rad/10/0/32"},
		{name: "comparison flag", args: []string{"x^2=4"}, wantResult: "x=2||x=-2", wantExpr: "x^2=4", wantOpts: "auto/rad/10/0/32", wantCompare: true},
		{name: "compound equation", args: []string{"2*x=4"}, wantResult: "x=2", wantExpr: "2*x=4", wantOpts: "auto/rad/10/0/32", wantCompare: true},
		{name: "exact big integer", args: []string{"2^128"}, wantResult: "340282366920938463463374607431768211456", wantExpr: "2^128", wantOpts: "auto/rad/10/0/32"},
		{name: "exact integral", args: []string{"--exact", "--fraction", "rational", "integrate(1/(1+x^2), 0, 1, x)"}, wantResult: "pi/4", wantExpr: "integrate(1/(1+x^2), 0, 1, x)", wantOpts: "rational/rad/10/0/32", wantExact: true},
		{name: "exact gaussian integral", args: []string{"--exact", "--fraction", "rational", "integrate(exp(-x^2), 0, infinity, x)"}, wantResult: "sqrt(pi)/2", wantExpr: "integrate(exp(-x^2), 0, infinity, x)", wantOpts: "rational/rad/10/0/32", wantExact: true},
		{name: "exact indefinite integral", args: []string{"--exact", "--fraction", "rational", "integrate(1/(1+x^2), x)"}, wantResult: "pi/2+arctan(x)", wantExpr: "integrate(1/(1+x^2), x)", wantOpts: "rational/rad/10/0/32", wantExact: true},
		{name: "exact radical", args: []string{"--exact", "sqrt(2)"}, wantResult: "sqrt(2)", wantExpr: "sqrt(2)", wantOpts: "auto/rad/10/0/32", wantExact: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exit, stdout, stderr := runCLI(t, tc.args, "")
			if exit != ExitOK {
				t.Fatalf("exit = %d, stdout=%q stderr=%q", exit, stdout, stderr)
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
			resp := decodeSuccess(t, stdout)
			checkEvalJSON(t, tc, resp)
			if got := optsString(resp); got != tc.wantOpts {
				t.Errorf("options = %q, want %q", got, tc.wantOpts)
			}
		})
	}
}

func TestRunEvalStdin(t *testing.T) {
	exit, stdout, _ := runCLI(t, nil, "2+2\n")
	if exit != ExitOK {
		t.Fatalf("exit = %d, want 0", exit)
	}
	resp := decodeSuccess(t, stdout)
	if resp.Result != "4" || resp.Expression != "2+2" {
		t.Errorf("result=%q expression=%q, want 4 / 2+2", resp.Result, resp.Expression)
	}

	exit, stdout, _ = runCLI(t, []string{"eval", "-"}, "  0xFF & 0x0F \n")
	if exit != ExitOK {
		t.Fatalf("dash exit = %d, want 0", exit)
	}
	resp = decodeSuccess(t, stdout)
	if resp.Result != "15" {
		t.Errorf("dash result = %q, want 15", resp.Result)
	}

	exit, stdout, _ = runCLI(t, nil, " \n\t\n")
	checkJSONFailure(t, exit, stdout, ExitUsage, "usage_error", "no expression provided on stdin")

	exit, stdout, _ = runCLI(t, []string{""}, "")
	checkJSONFailure(t, exit, stdout, ExitUsage, "usage_error", "expression is empty")

	tooLong := strings.Repeat("1", calc.MaxExpressionBytes+1)
	exit, stdout, _ = runCLI(t, nil, tooLong)
	checkJSONFailure(t, exit, stdout, ExitEval, "limit_exceeded", "8192")

	leading := strings.Repeat(" ", 8193) + "2+2"
	exit, stdout, _ = runCLI(t, nil, leading)
	checkJSONFailure(t, exit, stdout, ExitEval, "limit_exceeded", "8192")

	trailing := strings.Repeat("1", calc.MaxExpressionBytes) + strings.Repeat(" ", 100) + "+1"
	exit, stdout, _ = runCLI(t, nil, trailing)
	checkJSONFailure(t, exit, stdout, ExitEval, "limit_exceeded", "8192")
}

func TestReadExpressionFromStdinBoundary(t *testing.T) {
	atLimit := strings.Repeat("1", calc.MaxExpressionBytes) + "\r\n"
	expr, fail := readExpressionFromStdin(strings.NewReader(atLimit))
	if fail != nil || len(expr) != calc.MaxExpressionBytes {
		t.Fatalf("at-limit stdin: len=%d fail=%+v", len(expr), fail)
	}
	_, fail = readExpressionFromStdin(strings.NewReader(atLimit + " "))
	if fail == nil || fail.code != "limit_exceeded" || fail.exit != ExitEval {
		t.Fatalf("over-limit stdin failure = %+v, want limit_exceeded", fail)
	}
}

type errorCase struct {
	name       string
	args       []string
	wantExit   int
	wantCode   string
	wantSubstr string
}

func checkErrorCases(t *testing.T, cases []errorCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exit, stdout, stderr := runCLI(t, tc.args, "")
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
			checkJSONFailure(t, exit, stdout, tc.wantExit, tc.wantCode, tc.wantSubstr)
		})
	}
}

func TestRunEvalErrors(t *testing.T) {
	checkErrorCases(t, []errorCase{
		{name: "misplaced operator", args: []string{"2+"}, wantExit: ExitEval, wantCode: "invalid_expression", wantSubstr: "Misplaced operator"},
		{name: "division by zero", args: []string{"1/0"}, wantExit: ExitEval, wantCode: "invalid_expression", wantSubstr: "Division by zero"},
		{name: "blocked name", args: []string{"now"}, wantExit: ExitEval, wantCode: "blocked_expression", wantSubstr: "now"},
		{name: "blocked assignment", args: []string{"x=5"}, wantExit: ExitEval, wantCode: "blocked_expression", wantSubstr: "assignment"},
		{name: "blocked control char", args: []string{"co\x01mmand(\"ls\")"}, wantExit: ExitEval, wantCode: "blocked_expression", wantSubstr: "control"},
		{name: "unsolvable equation", args: []string{"x^2=-1"}, wantExit: ExitEval, wantCode: "invalid_expression", wantSubstr: "no real solution"},
		{name: "expression too deep", args: []string{strings.Repeat("[", calc.MaxNestingDepth+1) + "1"}, wantExit: ExitEval, wantCode: "limit_exceeded", wantSubstr: "nesting"},
		{name: "expression too long", args: []string{strings.Repeat("1", calc.MaxExpressionBytes+1)}, wantExit: ExitEval, wantCode: "limit_exceeded", wantSubstr: "8192"},
		{name: "result too large", args: []string{"--base", "16", "--timeout-ms", "5000", "2^300000"}, wantExit: ExitEval, wantCode: "limit_exceeded", wantSubstr: "output buffer"},
		{name: "timeout", args: []string{"--timeout-ms", "25", "sum(1/x^2, 1, 100000, x)"}, wantExit: ExitTimeout, wantCode: "timeout", wantSubstr: "timed out"},
	})
}

func TestRunTimeoutJSON(t *testing.T) {
	exit, stdout, _ := runCLI(t, []string{"--timeout-ms", "25", "sum(1/x^2, 1, 100000, x)"}, "")
	resp := checkJSONFailure(t, exit, stdout, ExitTimeout, "timeout", "25 ms")
	if resp.Expression != "sum(1/x^2, 1, 100000, x)" {
		t.Errorf("expression = %q", resp.Expression)
	}
}

func TestRunUsageErrors(t *testing.T) {
	checkErrorCases(t, []errorCase{
		{name: "precision zero", args: []string{"--precision", "0", "2+2"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "precision"},
		{name: "precision not int", args: []string{"--precision", "abc", "2+2"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "integer"},
		{name: "precision missing value", args: []string{"--precision"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "requires a value"},
		{name: "base too large", args: []string{"--base", "37", "2+2"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "base"},
		{name: "timeout zero", args: []string{"--timeout-ms", "0", "2+2"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "timeout-ms"},
		{name: "bits negative", args: []string{"--bits", "-1", "2+2"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "bits"},
		{name: "bad fraction", args: []string{"--fraction", "bogus", "2+2"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "fraction"},
		{name: "bad angle", args: []string{"--angle", "bogus", "2+2"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "angle"},
		{name: "bad format", args: []string{"--format", "yaml", "2+2"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "format"},
		{name: "format missing value", args: []string{"--format"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "requires a value"},
		{name: "unknown flag", args: []string{"--bogus", "2+2"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "unknown flag --bogus"},
		{name: "unknown equals flag", args: []string{"--bogus=1", "2+2"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "unknown flag --bogus"},
		{name: "empty expression", args: []string{""}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "empty"},
		{name: "batch positional", args: []string{"batch", "extra"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "no positional"},
		{name: "batch text", args: []string{"batch", "--format", "text"}, wantExit: ExitUsage, wantCode: "usage_error", wantSubstr: "JSONL"},
	})
}

func TestRunUsageErrorsText(t *testing.T) {
	exit, stdout, stderr := runCLI(t, []string{"--format", "text", "--bogus"}, "")
	if exit != ExitUsage || stdout != "" {
		t.Fatalf("exit=%d stdout=%q, want exit=2 and empty stdout", exit, stdout)
	}
	if !strings.Contains(stderr, "unknown flag --bogus") || !strings.Contains(stderr, shortUsage) {
		t.Errorf("stderr = %q, want unknown flag and usage hint", stderr)
	}

	exit, stdout, stderr = runCLI(t, []string{"--format", "text", "--precision", "0", "2+2"}, "")
	if exit != ExitUsage || stdout != "" || !strings.Contains(stderr, "precision") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
}

type textCase struct {
	name     string
	args     []string
	wantExit int
	wantOut  string
	wantErr  string
}

func checkTextCase(t *testing.T, tc textCase, exit int, stdout, stderr string) {
	t.Helper()
	if exit != tc.wantExit {
		t.Errorf("exit = %d, want %d", exit, tc.wantExit)
	}
	if stdout != tc.wantOut {
		t.Errorf("stdout = %q, want %q", stdout, tc.wantOut)
	}
	if tc.wantErr != "" && !strings.Contains(stderr, tc.wantErr) {
		t.Errorf("stderr = %q, want substring %q", stderr, tc.wantErr)
	}
}

func TestRunTextFormat(t *testing.T) {
	cases := []textCase{
		{name: "success", args: []string{"--format", "text", "2+2"}, wantExit: ExitOK, wantOut: "4\n"},
		{name: "base", args: []string{"--format=text", "--base", "16", "255"}, wantExit: ExitOK, wantOut: "0xff\n"},
		{name: "blocked", args: []string{"--format", "text", "now"}, wantExit: ExitEval, wantOut: "", wantErr: "calc: blocked:"},
		{name: "blocked has name", args: []string{"--format", "text", "now"}, wantExit: ExitEval, wantOut: "", wantErr: "now"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exit, stdout, stderr := runCLI(t, tc.args, "")
			checkTextCase(t, tc, exit, stdout, stderr)
		})
	}
}

func TestRunHelp(t *testing.T) {
	cases := [][]string{{"help"}, {"--help"}, {"-h"}, {"eval", "--help"}}
	for _, args := range cases {
		exit, stdout, stderr := runCLI(t, args, "")
		if exit != ExitOK || stderr != "" || !strings.HasPrefix(stdout, "calc - deterministic math") {
			t.Errorf("args=%v exit=%d stdout=%q stderr=%q", args, exit, stdout, stderr)
		}
		if !strings.Contains(stdout, "Exit codes:") {
			t.Errorf("help missing exit codes for args=%v", args)
		}
		if !strings.Contains(stdout, "--exact") || !strings.Contains(stdout, "Batch request fields") {
			t.Errorf("help missing exact/batch documentation for args=%v", args)
		}
	}
}

func checkVersionResponse(t *testing.T, resp versionResponse) {
	t.Helper()
	if !resp.OK || resp.Name != "calc" || resp.Version != Version || resp.Libqalculate == "" {
		t.Errorf("version response = %+v", resp)
	}
}

func TestRunVersionJSON(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}} {
		exit, stdout, stderr := runCLI(t, args, "")
		if exit != ExitOK || stderr != "" {
			t.Fatalf("args=%v exit=%d stderr=%q", args, exit, stderr)
		}
		var resp versionResponse
		if err := json.Unmarshal([]byte(stdout), &resp); err != nil {
			t.Fatalf("decode version %q: %v", stdout, err)
		}
		checkVersionResponse(t, resp)
	}
}

func TestRunVersionText(t *testing.T) {
	exit, stdout, stderr := runCLI(t, []string{"version", "--format", "text"}, "")
	want := "calc " + Version + " (libqalculate " + calc.BackendVersion() + ")\n"
	if exit != ExitOK || stdout != want || stderr != "" {
		t.Fatalf("text version: exit=%d stdout=%q stderr=%q want=%q", exit, stdout, stderr, want)
	}
}

type batchTestResponse struct {
	OK          bool            `json:"ok"`
	ID          json.RawMessage `json:"id"`
	Expression  string          `json:"expression"`
	Result      string          `json:"result"`
	Approximate bool            `json:"approximate"`
	Base        int             `json:"base"`
	Bits        int             `json:"bits"`
	Precision   int             `json:"precision"`
	Fraction    string          `json:"fraction"`
	Angle       string          `json:"angle"`
	Exact       bool            `json:"exact"`
	Error       apiError        `json:"error"`
	ExitCode    int             `json:"exit_code"`
}

func decodeBatch(t *testing.T, out string) []batchTestResponse {
	t.Helper()
	trimmed := strings.TrimSuffix(out, "\n")
	if trimmed == "" {
		return nil
	}
	var responses []batchTestResponse
	for _, line := range strings.Split(trimmed, "\n") {
		var resp batchTestResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("decode batch line %q: %v", line, err)
		}
		responses = append(responses, resp)
	}
	return responses
}

type batchWant struct {
	ok          bool
	id          string
	result      string
	code        string
	exit        int
	expr        string
	opts        string
	approximate bool
	exact       bool
}

func checkBatchResponse(t *testing.T, i int, resp batchTestResponse, want batchWant) {
	t.Helper()
	checkBatchIdentity(t, i, resp, want)
	checkBatchPayload(t, i, resp, want)
}

func checkBatchIdentity(t *testing.T, i int, resp batchTestResponse, want batchWant) {
	t.Helper()
	if resp.OK != want.ok {
		t.Errorf("line %d: ok = %v, want %v", i, resp.OK, want.ok)
	}
	if string(resp.ID) != want.id {
		t.Errorf("line %d: id = %q, want %q", i, resp.ID, want.id)
	}
	if resp.ExitCode != want.exit {
		t.Errorf("line %d: exit_code = %d, want %d", i, resp.ExitCode, want.exit)
	}
	if resp.Expression != want.expr {
		t.Errorf("line %d: expression = %q, want %q", i, resp.Expression, want.expr)
	}
}

func checkBatchPayload(t *testing.T, i int, resp batchTestResponse, want batchWant) {
	t.Helper()
	if want.result != "" && resp.Result != want.result {
		t.Errorf("line %d: result = %q, want %q", i, resp.Result, want.result)
	}
	if want.code != "" && resp.Error.Code != want.code {
		t.Errorf("line %d: error code = %q, want %q", i, resp.Error.Code, want.code)
	}
	if want.opts != "" {
		got := optsString(successResponse{
			Fraction:  resp.Fraction,
			Angle:     resp.Angle,
			Base:      resp.Base,
			Bits:      resp.Bits,
			Precision: resp.Precision,
		})
		if got != want.opts {
			t.Errorf("line %d: options = %q, want %q", i, got, want.opts)
		}
	}
	if want.approximate != resp.Approximate {
		t.Errorf("line %d: approximate = %v, want %v", i, resp.Approximate, want.approximate)
	}
	if want.exact != resp.Exact {
		t.Errorf("line %d: exact = %v, want %v", i, resp.Exact, want.exact)
	}
}

func TestRunBatchSuccess(t *testing.T) {
	input := strings.Join([]string{
		`{"id":"a","expr":"2^100"}`,
		``,
		`{"id":2,"expr":"0xFF & 0x0F","options":{"base":16}}`,
		`   `,
		`{"expr":"0.1+0.2","options":{"fraction":"rational"}}`,
		`{"id":"d","expr":"sin(90)","options":{"angle":"deg"}}`,
		`{"id":"e","expr":"1/3","options":{"fraction":"decimal","precision":10}}`,
		``,
	}, "\n")
	exit, stdout, stderr := runCLI(t, []string{"batch"}, input)
	if exit != ExitOK || stderr != "" {
		t.Fatalf("exit=%d stderr=%q stdout=%q", exit, stderr, stdout)
	}
	responses := decodeBatch(t, stdout)
	if len(responses) != 5 {
		t.Fatalf("got %d responses, want 5: %s", len(responses), stdout)
	}
	wants := []batchWant{
		{ok: true, id: `"a"`, result: "1267650600228229401496703205376", exit: 0, expr: "2^100", opts: "auto/rad/10/0/32"},
		{ok: true, id: `2`, result: "0xf", exit: 0, expr: "0xFF & 0x0F", opts: "auto/rad/16/0/32"},
		{ok: true, id: ``, result: "3/10", exit: 0, expr: "0.1+0.2", opts: "rational/rad/10/0/32"},
		{ok: true, id: `"d"`, result: "1", exit: 0, expr: "sin(90)", opts: "auto/deg/10/0/32"},
		{ok: true, id: `"e"`, result: "0.3333333333", exit: 0, expr: "1/3", opts: "decimal/rad/10/0/10", approximate: true},
	}
	for i, want := range wants {
		checkBatchResponse(t, i, responses[i], want)
	}
	firstLine, _, _ := strings.Cut(stdout, "\n")
	prefix := `{"ok":true,"id":"a","expression":"2^100","result":"1267650600228229401496703205376"`
	if !strings.HasPrefix(firstLine, prefix) {
		t.Errorf("first line field order/prefix = %q, want prefix %q", firstLine, prefix)
	}
}

func TestRunBatchTopLevelAndExactOptions(t *testing.T) {
	input := strings.Join([]string{
		`{"id":"a","expr":"0.1+0.2 - 0.3","fraction":"rational"}`,
		`{"id":"b","expr":"0.1+0.2","fraction":"rational","options":{"fraction":"decimal"}}`,
		`{"id":"c","expr":"integrate(1/(1+x^2), 0, 1, x)","exact":true,"fraction":"rational"}`,
		`{"id":"d","expr":"integrate(exp(-x^2), 0, infinity, x)","options":{"exact":true,"fraction":"rational"}}`,
		`{"id":"bad","expr":"1+1","fraction":"bogus"}`,
		`{"id":"bad2","expr":"1+1","base":99}`,
		``,
	}, "\n")
	exit, stdout, stderr := runCLI(t, []string{"batch"}, input)
	if exit != ExitUsage || stderr != "" {
		t.Fatalf("exit=%d stderr=%q stdout=%q", exit, stderr, stdout)
	}
	responses := decodeBatch(t, stdout)
	wants := []batchWant{
		{ok: true, id: `"a"`, result: "0", exit: 0, expr: "0.1+0.2 - 0.3", opts: "rational/rad/10/0/32"},
		{ok: true, id: `"b"`, result: "0.3", exit: 0, expr: "0.1+0.2", opts: "decimal/rad/10/0/32"},
		{ok: true, id: `"c"`, result: "pi/4", exit: 0, expr: "integrate(1/(1+x^2), 0, 1, x)", opts: "rational/rad/10/0/32", exact: true},
		{ok: true, id: `"d"`, result: "sqrt(pi)/2", exit: 0, expr: "integrate(exp(-x^2), 0, infinity, x)", opts: "rational/rad/10/0/32", exact: true},
		{ok: false, id: `"bad"`, code: "usage_error", exit: 2, expr: "1+1"},
		{ok: false, id: `"bad2"`, code: "usage_error", exit: 2, expr: "1+1"},
	}
	if len(responses) != len(wants) {
		t.Fatalf("got %d responses, want %d: %s", len(responses), len(wants), stdout)
	}
	for i, want := range wants {
		checkBatchResponse(t, i, responses[i], want)
	}
}

func TestRunBatchMixedErrors(t *testing.T) {
	input := strings.Join([]string{
		`{"id":"a","expr":"2+2"}`,
		`{"id":7,"expr":"now"}`,
		`not json`,
		`{"id":"c","expr":"2+2","options":{"base":99}}`,
		`{"expr":"2+2","bogus":1}`,
		`{"id":"e"}`,
		`{"id":"f","expr":"1+1","options":{"fraction":"bogus"}}`,
		`{"id":"g","expr":"0xFF & 0x0F","options":{"base":16}}`,
		``,
	}, "\n")
	exit, stdout, stderr := runCLI(t, []string{"batch"}, input)
	if exit != ExitUsage || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", exit, stderr)
	}
	responses := decodeBatch(t, stdout)
	if len(responses) != 8 {
		t.Fatalf("got %d responses, want 8", len(responses))
	}
	wants := []batchWant{
		{ok: true, id: `"a"`, result: "4", exit: 0, expr: "2+2", opts: "auto/rad/10/0/32"},
		{ok: false, id: `7`, code: "blocked_expression", exit: 1, expr: "now"},
		{ok: false, id: ``, code: "usage_error", exit: 2, expr: ""},
		{ok: false, id: `"c"`, code: "usage_error", exit: 2, expr: "2+2"},
		{ok: false, id: ``, code: "usage_error", exit: 2, expr: ""},
		{ok: false, id: `"e"`, code: "usage_error", exit: 2, expr: ""},
		{ok: false, id: `"f"`, code: "usage_error", exit: 2, expr: "1+1"},
		{ok: true, id: `"g"`, result: "0xf", exit: 0, expr: "0xFF & 0x0F", opts: "auto/rad/16/0/32"},
	}
	for i, want := range wants {
		checkBatchResponse(t, i, responses[i], want)
	}
}

func TestRunBatchTimeoutAggregation(t *testing.T) {
	input := strings.Join([]string{
		`{"id":"slow","expr":"sum(1/x^2, 1, 100000, x)","options":{"timeout_ms":25}}`,
		`{"id":"bad","expr":"2+"}`,
		`not json`,
	}, "\n")
	exit, stdout, stderr := runCLI(t, []string{"batch"}, input)
	if exit != ExitTimeout || stderr != "" {
		t.Fatalf("exit=%d stderr=%q stdout=%q", exit, stderr, stdout)
	}
	responses := decodeBatch(t, stdout)
	wants := []batchWant{
		{ok: false, id: `"slow"`, code: "timeout", exit: 3, expr: "sum(1/x^2, 1, 100000, x)"},
		{ok: false, id: `"bad"`, code: "invalid_expression", exit: 1, expr: "2+"},
		{ok: false, id: ``, code: "usage_error", exit: 2, expr: ""},
	}
	for i, want := range wants {
		checkBatchResponse(t, i, responses[i], want)
	}
}

func TestRunBatchGlobalFlags(t *testing.T) {
	exit, stdout, stderr := runCLI(t, []string{"batch", "--base", "16"}, "{\"expr\":\"255\"}\n")
	if exit != ExitOK || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", exit, stderr)
	}
	responses := decodeBatch(t, stdout)
	if len(responses) != 1 || responses[0].Result != "0xff" || responses[0].Base != 16 {
		t.Fatalf("responses = %+v", responses)
	}
}

func TestRunBatchInputLimits(t *testing.T) {
	exit, stdout, _ := runCLI(t, []string{"batch"}, "")
	if exit != ExitOK || stdout != "" {
		t.Fatalf("empty batch: exit=%d stdout=%q", exit, stdout)
	}

	exit, stdout, _ = runCLI(t, []string{"batch"}, strings.Repeat("x", maxBatchLineBytes+1))
	checkJSONFailure(t, exit, stdout, ExitUsage, "usage_error", "exceeds")

	many := strings.Repeat("{\"expr\":\"1\"}\n", maxBatchItems+1)
	exit, stdout, _ = runCLI(t, []string{"batch"}, many)
	checkJSONFailure(t, exit, stdout, ExitUsage, "usage_error", "batch exceeds")

	exit, stdout, _ = runCLI(t, []string{"batch"}, "{\"id\":\"\xff\",\"expr\":\"1\"}\n")
	checkJSONFailure(t, exit, stdout, ExitUsage, "usage_error", "UTF-8")
}

func TestClassifyError(t *testing.T) {
	cases := []struct {
		err  error
		code string
		exit int
	}{
		{calc.ErrSyntax, "invalid_expression", ExitEval},
		{calc.ErrBlocked, "blocked_expression", ExitEval},
		{calc.ErrTooLarge, "limit_exceeded", ExitEval},
		{calc.ErrTimeout, "timeout", ExitTimeout},
		{calc.ErrInvalidArg, "usage_error", ExitUsage},
		{calc.ErrBackend, "backend_error", ExitBackend},
		{calc.ErrNilWorkspace, "backend_error", ExitBackend},
	}
	for _, tc := range cases {
		code, exit := classifyError(tc.err)
		if code != tc.code || exit != tc.exit {
			t.Errorf("classifyError(%v) = (%q, %d), want (%q, %d)", tc.err, code, exit, tc.code, tc.exit)
		}
	}
}

func TestDetectFormatHint(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, formatJSON},
		{[]string{"--format", "text"}, formatText},
		{[]string{"--format=text"}, formatText},
		{[]string{"--format", "json"}, formatJSON},
		{[]string{"--", "--format", "text"}, formatJSON},
		{[]string{"--format", "text", "--bogus"}, formatText},
		{[]string{"--format=text", "--format=json", "--bogus"}, formatJSON},
		{[]string{"--format", "text", "--format", "json", "--bogus"}, formatJSON},
		{[]string{"--format", "text", "--format=yaml"}, formatText},
	}
	for _, tc := range cases {
		if got := detectFormatHint(tc.args); got != tc.want {
			t.Errorf("detectFormatHint(%v) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("boom write")
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("boom read")
}

func TestRunIOFailures(t *testing.T) {
	var stderr bytes.Buffer
	exit := Run([]string{"2+2"}, strings.NewReader(""), failingWriter{}, &stderr)
	if exit != ExitIO || !strings.Contains(stderr.String(), "failed to write output") {
		t.Errorf("eval write failure: exit=%d stderr=%q", exit, stderr.String())
	}

	stderr.Reset()
	exit = Run([]string{"batch"}, strings.NewReader("{\"expr\":\"2+2\"}\n"), failingWriter{}, &stderr)
	if exit != ExitIO || !strings.Contains(stderr.String(), "failed to write output") {
		t.Errorf("batch write failure: exit=%d stderr=%q", exit, stderr.String())
	}

	var stdout, errBuf bytes.Buffer
	exit = Run([]string{"-"}, failingReader{}, &stdout, &errBuf)
	checkJSONFailure(t, exit, stdout.String(), ExitIO, "io_error", "stdin")

	stdout.Reset()
	errBuf.Reset()
	exit = Run([]string{"batch"}, failingReader{}, &stdout, &errBuf)
	checkJSONFailure(t, exit, stdout.String(), ExitIO, "io_error", "batch")
}

func TestRunWriterFailuresOnHelpAndVersion(t *testing.T) {
	var stderr bytes.Buffer
	if exit := Run([]string{"help"}, strings.NewReader(""), failingWriter{}, &stderr); exit != ExitIO {
		t.Errorf("help write failure exit = %d, want %d", exit, ExitIO)
	}
	if exit := Run([]string{"version"}, strings.NewReader(""), failingWriter{}, &stderr); exit != ExitIO {
		t.Errorf("version write failure exit = %d, want %d", exit, ExitIO)
	}
}

func TestIsTerminal(t *testing.T) {
	if isTerminal(strings.NewReader("")) {
		t.Error("strings.Reader must not be treated as a terminal")
	}
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("open %s: %v", os.DevNull, err)
	}
	defer func() { _ = devNull.Close() }()
	if !isTerminal(devNull) {
		t.Errorf("%s should be a character device", os.DevNull)
	}
}
