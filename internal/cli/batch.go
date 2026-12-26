// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/xDarkicex/calc-cli/calc"
)

const (
	maxBatchItems     = 10000
	maxBatchLineBytes = 1 << 20
)

type batchWireItem struct {
	ID        json.RawMessage   `json:"id"`
	Expr      *string           `json:"expr"`
	Options   *batchWireOptions `json:"options"`
	Precision *int              `json:"precision"`
	TimeoutMS *int              `json:"timeout_ms"`
	Base      *int              `json:"base"`
	Bits      *int              `json:"bits"`
	Fraction  *string           `json:"fraction"`
	Angle     *string           `json:"angle"`
	Exact     *bool             `json:"exact"`
}

type batchWireOptions struct {
	Precision *int    `json:"precision"`
	TimeoutMS *int    `json:"timeout_ms"`
	Base      *int    `json:"base"`
	Bits      *int    `json:"bits"`
	Fraction  *string `json:"fraction"`
	Angle     *string `json:"angle"`
	Exact     *bool   `json:"exact"`
}

// batchJobs is a structure-of-arrays batch: one parallel slice per field, with
// index i describing item i. This keeps the batch representation compact and
// avoids per-item wrapper objects on the evaluation path.
type batchJobs struct {
	ids   []json.RawMessage
	exprs []string
	opts  []calc.Options
	errs  []error
}

func newBatchJobs() *batchJobs {
	const initialCap = 64
	return &batchJobs{
		ids:   make([]json.RawMessage, 0, initialCap),
		exprs: make([]string, 0, initialCap),
		opts:  make([]calc.Options, 0, initialCap),
		errs:  make([]error, 0, initialCap),
	}
}

func (j *batchJobs) add(id json.RawMessage, expr string, opts calc.Options, err error) {
	j.ids = append(j.ids, cloneID(id))
	j.exprs = append(j.exprs, expr)
	j.opts = append(j.opts, opts)
	j.errs = append(j.errs, err)
}

func cloneID(id json.RawMessage) json.RawMessage {
	if len(id) == 0 {
		return nil
	}
	return append(json.RawMessage(nil), id...)
}

func runBatch(cfg cliConfig, stdin io.Reader, stdout, stderr io.Writer) int {
	if cfg.format != formatJSON {
		fail := &cliFailure{code: "usage_error", message: "batch always emits JSONL; --format text is not supported", exit: ExitUsage}
		return reportFailure(formatJSON, stdout, stderr, fail, nil, "")
	}
	if len(cfg.positional) > 0 {
		fail := &cliFailure{code: "usage_error", message: "batch reads JSONL from stdin and accepts no positional arguments", exit: ExitUsage}
		return reportFailure(formatJSON, stdout, stderr, fail, nil, "")
	}
	jobs, fail := readBatchJobs(stdin, cfg.opts)
	if fail != nil {
		return reportFailure(formatJSON, stdout, stderr, fail, nil, "")
	}
	exit, err := executeBatch(jobs, stdout)
	if err != nil {
		return writeFailureStderr(stderr, err)
	}
	return exit
}

func readBatchJobs(in io.Reader, defaults calc.Options) (*batchJobs, *cliFailure) {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), maxBatchLineBytes)
	jobs := newBatchJobs()
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		if len(jobs.exprs) >= maxBatchItems {
			return nil, &cliFailure{
				code:    "usage_error",
				message: fmt.Sprintf("batch exceeds %d items", maxBatchItems),
				exit:    ExitUsage,
			}
		}
		appendBatchLine(jobs, lineNo, line, defaults)
	}
	if err := scanner.Err(); err != nil {
		return nil, batchScanFailure(err)
	}
	return jobs, nil
}

func batchScanFailure(err error) *cliFailure {
	if errors.Is(err, bufio.ErrTooLong) {
		return &cliFailure{
			code:    "usage_error",
			message: fmt.Sprintf("batch line exceeds %d-byte limit", maxBatchLineBytes),
			exit:    ExitUsage,
		}
	}
	return &cliFailure{
		code:    "io_error",
		message: fmt.Sprintf("failed to read batch input: %v", err),
		exit:    ExitIO,
	}
}

func appendBatchLine(jobs *batchJobs, lineNo int, line []byte, defaults calc.Options) {
	item, err := decodeBatchItem(line)
	if err != nil {
		jobs.add(nil, "", defaults, fmt.Errorf("line %d: invalid JSON request: %v", lineNo, err))
		return
	}
	expr := ""
	if item.Expr != nil {
		expr = strings.TrimSpace(*item.Expr)
	}
	if expr == "" {
		jobs.add(item.ID, "", defaults, fmt.Errorf("line %d: expr is required and must not be empty", lineNo))
		return
	}
	opts := defaults
	if err := applyItemOptions(&item, &opts); err != nil {
		jobs.add(item.ID, expr, opts, fmt.Errorf("line %d: %v", lineNo, err))
		return
	}
	jobs.add(item.ID, expr, opts, nil)
}

func applyItemOptions(item *batchWireItem, dst *calc.Options) error {
	top := batchWireOptions{
		Precision: item.Precision,
		TimeoutMS: item.TimeoutMS,
		Base:      item.Base,
		Bits:      item.Bits,
		Fraction:  item.Fraction,
		Angle:     item.Angle,
		Exact:     item.Exact,
	}
	if err := top.applyFields(dst); err != nil {
		return err
	}
	if err := item.Options.applyFields(dst); err != nil {
		return err
	}
	return dst.Validate()
}

func decodeBatchItem(line []byte) (batchWireItem, error) {
	var item batchWireItem
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&item); err != nil {
		return item, err
	}
	if err := ensureJSONEOF(dec); err != nil {
		return item, err
	}
	if len(item.ID) > 0 && !utf8.Valid(item.ID) {
		return item, errors.New("id is not valid UTF-8")
	}
	return item, nil
}

func ensureJSONEOF(dec *json.Decoder) error {
	var extra json.RawMessage
	err := dec.Decode(&extra)
	if err == io.EOF {
		return nil
	}
	if err == nil {
		return errors.New("trailing data after JSON object")
	}
	return err
}

func (o *batchWireOptions) applyFields(dst *calc.Options) error {
	if o == nil {
		return nil
	}
	applyBatchNumeric(o, dst)
	return applyBatchEnums(o, dst)
}

func applyBatchNumeric(o *batchWireOptions, dst *calc.Options) {
	if o.Precision != nil {
		dst.Precision = *o.Precision
	}
	if o.TimeoutMS != nil {
		dst.TimeoutMS = *o.TimeoutMS
	}
	if o.Base != nil {
		dst.Base = *o.Base
	}
	if o.Bits != nil {
		dst.Bits = *o.Bits
	}
	if o.Exact != nil {
		dst.Exact = *o.Exact
	}
}

func applyBatchEnums(o *batchWireOptions, dst *calc.Options) error {
	if err := applyBatchFraction(o.Fraction, dst); err != nil {
		return err
	}
	return applyBatchAngle(o.Angle, dst)
}

func applyBatchFraction(value *string, dst *calc.Options) error {
	if value == nil {
		return nil
	}
	mode, ok := calc.ParseFraction(*value)
	if !ok {
		return fmt.Errorf("options.fraction must be auto, decimal, or rational (got %q)", *value)
	}
	dst.Fraction = mode
	return nil
}

func applyBatchAngle(value *string, dst *calc.Options) error {
	if value == nil {
		return nil
	}
	mode, ok := calc.ParseAngle(*value)
	if !ok {
		return fmt.Errorf("options.angle must be rad, deg, or grad (got %q)", *value)
	}
	dst.Angle = mode
	return nil
}

func executeBatch(jobs *batchJobs, out io.Writer) (int, error) {
	bw := bufio.NewWriter(out)
	enc := json.NewEncoder(bw)
	enc.SetEscapeHTML(false)
	eng := calc.New()
	ws := calc.NewWorkspace()
	exit := ExitOK
	for i := range jobs.exprs {
		code, err := writeBatchItem(enc, eng, ws, jobs, i)
		if err != nil {
			return ExitIO, err
		}
		if code > exit {
			exit = code
		}
	}
	if err := bw.Flush(); err != nil {
		return ExitIO, err
	}
	return exit, nil
}

func writeBatchItem(enc *json.Encoder, eng *calc.Engine, ws *calc.Workspace, jobs *batchJobs, i int) (int, error) {
	if jobs.errs[i] != nil {
		fail := &cliFailure{code: "usage_error", message: jobs.errs[i].Error(), exit: ExitUsage}
		resp := newFailureResponse(jobs.ids[i], fail)
		resp.Expression = jobs.exprs[i]
		return fail.exit, enc.Encode(resp)
	}
	res, err := eng.Eval(jobs.exprs[i], jobs.opts[i], ws)
	if err != nil {
		fail := failureFromResult(res, err)
		resp := newFailureResponse(jobs.ids[i], fail)
		resp.Expression = jobs.exprs[i]
		return fail.exit, enc.Encode(resp)
	}
	resp := newSuccessResponse(jobs.ids[i], jobs.exprs[i], jobs.opts[i], res)
	return ExitOK, enc.Encode(resp)
}
