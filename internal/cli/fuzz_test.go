// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/xDarkicex/calc-cli/calc"
)

// FuzzEvalCLI exercises argument parsing plus single-expression evaluation
// with the timeout pinned to 5 ms; every response must be one valid JSON line.
func FuzzEvalCLI(f *testing.F) {
	type seed struct {
		expr                  string
		precision, base, bits int
		fraction, angle       string
	}
	seeds := []seed{
		{"2+2", 32, 10, 0, "auto", "rad"},
		{"1/3", 10, 10, 0, "decimal", "rad"},
		{"~0xFF", 32, 16, 64, "auto", "rad"},
		{"sin(90)", 32, 10, 0, "auto", "deg"},
		{"2+", 32, 10, 0, "auto", "rad"},
		{"2+2", 0, 10, 0, "auto", "rad"},
		{"2+2", 32, 99, 0, "auto", "rad"},
		{"2+2", 32, 10, 0, "bogus", "rad"},
	}
	for _, s := range seeds {
		f.Add(s.expr, s.precision, s.base, s.bits, s.fraction, s.angle)
	}
	f.Fuzz(func(t *testing.T, expr string, precision, base, bits int, fraction, angle string) {
		args := []string{
			"--timeout-ms", "5",
			"--precision", strconv.Itoa(precision),
			"--base", strconv.Itoa(base),
			"--bits", strconv.Itoa(bits),
			"--fraction", fraction,
			"--angle", angle,
			"--", expr,
		}
		checkJSONRun(t, args, "")
	})
}

// FuzzBatchEval checks the JSONL batch response contract for synthesized
// requests, again with a 5 ms per-item timeout.
func FuzzBatchEval(f *testing.F) {
	type seed struct {
		expr                  string
		precision, base, bits int
		fraction, angle       string
	}
	seeds := []seed{
		{"2+2", 32, 10, 0, "auto", "rad"},
		{"now", 32, 10, 0, "auto", "rad"},
		{"~0xFF", 32, 16, 64, "auto", "rad"},
		{"1/3", 10, 10, 0, "decimal", "rad"},
		{"2+2", 0, 10, 0, "auto", "rad"},
	}
	for _, s := range seeds {
		f.Add(s.expr, s.precision, s.base, s.bits, s.fraction, s.angle)
	}
	f.Fuzz(func(t *testing.T, expr string, precision, base, bits int, fraction, angle string) {
		line, err := batchRequestLine(expr, precision, base, bits, fraction, angle)
		if err != nil {
			t.Fatalf("marshal batch request: %v", err)
		}
		checkJSONRun(t, []string{"batch"}, line)
	})
}

func batchRequestLine(expr string, precision, base, bits int, fraction, angle string) (string, error) {
	type options struct {
		Precision int    `json:"precision"`
		TimeoutMS int    `json:"timeout_ms"`
		Base      int    `json:"base"`
		Bits      int    `json:"bits"`
		Fraction  string `json:"fraction"`
		Angle     string `json:"angle"`
	}
	type request struct {
		ID      string  `json:"id"`
		Expr    string  `json:"expr"`
		Options options `json:"options"`
	}
	data, err := json.Marshal(request{
		ID:   "fuzz",
		Expr: expr,
		Options: options{
			Precision: precision,
			TimeoutMS: 5,
			Base:      base,
			Bits:      bits,
			Fraction:  fraction,
			Angle:     angle,
		},
	})
	if err != nil {
		return "", err
	}
	return string(data) + "\n", nil
}

// FuzzBatchRead checks the JSONL reader's structure-of-arrays invariants for
// arbitrary input bytes without evaluating anything.
func FuzzBatchRead(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"expr":"2+2"}` + "\n"),
		[]byte(`{"id":"a","expr":"1/3","options":{"fraction":"decimal","precision":10}}` + "\n"),
		[]byte("\n  \n"),
		[]byte("not json\n"),
		[]byte(`{"expr":"1","options":{"base":99}}` + "\n"),
		[]byte(`{"expr":"1","bogus":1}` + "\n"),
		[]byte(`{"expr":"1"} {"expr":"2"}` + "\n"),
		[]byte("{\"id\":1,\"expr\":\"1\"}\r\n"),
		[]byte(`{"expr":""}` + "\n"),
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		jobs, fail := readBatchJobs(bytes.NewReader(data), calc.DefaultOptions())
		checkBatchJobs(t, jobs, fail)
	})
}

func checkBatchJobs(t *testing.T, jobs *batchJobs, fail *cliFailure) {
	t.Helper()
	if fail != nil {
		checkBatchReadFailure(t, fail)
		return
	}
	if jobs == nil {
		t.Fatal("readBatchJobs returned nil jobs without failure")
	}
	checkBatchJobsShape(t, jobs)
}

func checkBatchReadFailure(t *testing.T, fail *cliFailure) {
	t.Helper()
	if fail.exit != ExitUsage && fail.exit != ExitIO {
		t.Fatalf("batch failure exit = %d, want %d or %d", fail.exit, ExitUsage, ExitIO)
	}
	if fail.code != "usage_error" && fail.code != "io_error" {
		t.Fatalf("batch failure code = %q", fail.code)
	}
	if fail.message == "" {
		t.Fatal("batch failure has empty message")
	}
}

func checkBatchJobsShape(t *testing.T, jobs *batchJobs) {
	t.Helper()
	n := len(jobs.exprs)
	if len(jobs.ids) != n || len(jobs.opts) != n || len(jobs.errs) != n {
		t.Fatalf("unaligned batch SoA: ids=%d exprs=%d opts=%d errs=%d",
			len(jobs.ids), len(jobs.exprs), len(jobs.opts), len(jobs.errs))
	}
	if n > maxBatchItems {
		t.Fatalf("batch has %d jobs, limit %d", n, maxBatchItems)
	}
	for i := range n {
		checkBatchJob(t, jobs, i)
	}
}

func checkBatchJob(t *testing.T, jobs *batchJobs, i int) {
	t.Helper()
	if id := jobs.ids[i]; len(id) > 0 && !json.Valid(id) {
		t.Fatalf("job %d id is not valid JSON: %q", i, id)
	}
	if jobs.errs[i] == nil && jobs.opts[i].Validate() != nil {
		t.Fatalf("job %d has no error but invalid options: %+v", i, jobs.opts[i])
	}
}

// FuzzParseCLI fuzzes the hand-written flag parser with NUL-separated argv.
func FuzzParseCLI(f *testing.F) {
	seeds := []string{
		"2+2", "--base\x0016\x00255", "--base=16\x00255",
		"eval\x00--format\x00text\x002+2", "batch\x00--base\x0016",
		"version\x00--format\x00text", "help", "-h", "--\x00-5+3",
		"--precision\x000\x002+2", "--bogus", "--fraction\x00bogus", "--",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		args := strings.Split(raw, "\x00")
		cfg, err := parseCLI(args)
		checkParseCLI(t, args, cfg, err)
	})
}

func checkParseCLI(t *testing.T, args []string, cfg cliConfig, err error) {
	t.Helper()
	if err != nil {
		if err.Error() == "" {
			t.Fatalf("parseCLI(%q) returned an empty error", args)
		}
		return
	}
	if cfg.format != formatJSON && cfg.format != formatText {
		t.Fatalf("parseCLI(%q) format = %q", args, cfg.format)
	}
	if !validCommand(cfg.command) {
		t.Fatalf("parseCLI(%q) command = %q", args, cfg.command)
	}
}

func validCommand(cmd string) bool {
	switch cmd {
	case cmdEval, cmdBatch, cmdVersion, cmdHelp:
		return true
	default:
		return false
	}
}

type fuzzResponse struct {
	OK         bool   `json:"ok"`
	Expression string `json:"expression"`
	Result     string `json:"result"`
	Error      struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	ExitCode int `json:"exit_code"`
}

func checkJSONRun(t *testing.T, args []string, stdin string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code := Run(args, strings.NewReader(stdin), &out, &errBuf)
	if code < ExitOK || code > ExitIO {
		t.Fatalf("Run(%q) exit = %d", args, code)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("Run(%q) stderr = %q, want empty", args, errBuf.String())
	}
	if !utf8.Valid(out.Bytes()) {
		t.Fatalf("Run(%q) stdout is not valid UTF-8: %q", args, out.Bytes())
	}
	checkJSONLine(t, code, out.Bytes())
}

func checkJSONLine(t *testing.T, code int, out []byte) {
	t.Helper()
	if len(out) == 0 || out[len(out)-1] != '\n' {
		t.Fatalf("stdout missing trailing newline: %q", out)
	}
	body := out[:len(out)-1]
	if bytes.IndexByte(body, '\n') >= 0 {
		t.Fatalf("stdout has multiple lines: %q", out)
	}
	if !json.Valid(body) {
		t.Fatalf("stdout is not valid JSON: %q", body)
	}
	var resp fuzzResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode stdout %q: %v", body, err)
	}
	checkResponseShape(t, code, resp)
}

func checkResponseShape(t *testing.T, code int, resp fuzzResponse) {
	t.Helper()
	if code == ExitOK {
		if !resp.OK || resp.Result == "" {
			t.Fatalf("success response shape: %+v", resp)
		}
		return
	}
	if resp.OK || resp.ExitCode != code {
		t.Fatalf("failure response shape: exit=%d resp=%+v", code, resp)
	}
	if !validErrorCode(resp.Error.Code) || resp.Error.Message == "" {
		t.Fatalf("failure error shape: %+v", resp.Error)
	}
}

func validErrorCode(code string) bool {
	switch code {
	case "invalid_expression", "blocked_expression", "limit_exceeded",
		"timeout", "usage_error", "backend_error", "io_error":
		return true
	default:
		return false
	}
}
