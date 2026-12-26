# CLAUDE.md

Working rules for this repository. Read this before changing code.

## What this is

`calc` is a deterministic math and bitwise calculator for agents. It is a Go
binary that links `libqalculate` through a flat C ABI C++ trampoline.
The command-line contract (JSON on stdout, stable error codes, exit codes,
JSONL batch mode) is the product. Treat it as an API, not a debug script.

## Commands

```sh
make build       # bin/calc, version stamped via -ldflags
make test        # go test ./...
make race        # go test -race ./...
make vet         # go vet ./...
make staticcheck # staticcheck ./...      (required tool)
make cc          # gocyclo -over 9 .       (required tool; cc < 10)
make lint        # golangci-lint run ./... (extra, if installed)
make bench       # BenchmarkEval -benchmem; must stay 0 allocs/op
make check       # fmt-check + vet + staticcheck + cc + test + race
make clean
```

`make check` is the merge gate. Run it before saying work is done. `go test
-race` can print a harmless macOS linker warning about `LC_DYSYMTAB`; the tests
must still pass.

## Architecture map

| Path | Responsibility |
| --- | --- |
| `main.go` | Only calls `cli.Run(...)` and exits with its code |
| `internal/cli/run.go` | Command dispatch, stream injection, exit code constants |
| `internal/cli/args.go` | Hand-written flag parser (`--flag value`, `--flag=value`, flags anywhere) |
| `internal/cli/eval.go` | Single expression input (args or stdin), JSON/text response |
| `internal/cli/batch.go` | JSONL batch wire types, SoA storage, streaming responses |
| `internal/cli/output.go` | Response structs, error mapping, JSON encoder policy |
| `internal/cli/help.go` | Help text and short usage hint |
| `calc/calc.go` | cgo preamble, `Engine`, `Workspace`, `Eval` hot path, limits |
| `calc/calc_shim.h` | Flat C ABI, status/flag/mode constants, C buffer limits |
| `calc/calc_shim.cc` | The only file allowed to include libqalculate headers |
| `calc/policy.go` | Allocation-free deterministic policy scanner |
| `calc/options.go` | `Options`, defaults, validation, mode parsing |
| `calc/status.go` | `Status` values, sentinel errors, status-to-error mapping |
| `assets/` | Self-contained README SVG banners and feature icons |

## Non-negotiable rules

### 1. Zero Go allocations on the evaluation hot path

`Engine.Eval` into a reused `Workspace` must perform **0 Go heap allocations
per call** in steady state. This is enforced by `TestZeroAllocs`
(`testing.AllocsPerRun(..., 0)`) and `BenchmarkEval` (`0 B/op, 0 allocs/op`).

- Callers supply a reusable `Workspace`; output buffers are fixed arrays on it.
- Never pass pointers to local Go variables into cgo on the hot path. cgo marks
  them as escaping and they allocate. Store output metadata (`resultLen`,
  `parsedLen`, `warningLen`, `flags`, `warnLen`) in `Workspace` and pass
  pointers to those fields instead.
- Never use `C.CString`, `C.GoString`, `fmt.Errorf`, `fmt.Sprintf`, map lookups
  with string keys, `string([]byte)`, or JSON encoding inside `calc`'s hot
  path. Use sentinel errors, byte-level policy checks, and caller-owned buffers.
- Policy rejection paths should also avoid allocations: write messages with
  `Workspace.setWarning` / `appendWarning` / `appendWarningBytes`.
- The zero-allocation rule is about the Go heap wrapper. C++/libqalculate
  internals still allocate; do not claim otherwise. CLI encoding and batch
  parsing are outside the hot path and may allocate.
- Do not "fix" an allocation by adding `//go:nocheckptr` or unsafe hacks. Move
  the state into `Workspace` or return a sentinel.

### 2. Structure of Arrays (SoA) for collections

Multi-record data is stored structure-of-arrays, not arrays of wrapper structs.
The batch pipeline is the reference:

```go
type batchJobs struct {
    ids   []json.RawMessage
    exprs []string
    opts  []calc.Options
    errs  []error
}
```

- Keep parallel slices perfectly aligned: every `add` appends to all of them.
- Do not replace `batchJobs` with `[]batchItem` or add per-item heap objects to
  the evaluation loop.
- Small single-record configs (`Options`, C++ `EvalRequest`/`EvalOutput`, JSON
  response structs) are fine as structs; SoA applies to collections.
- Non-batch collections of many same-shaped values should follow the same
  pattern when they are on a hot or high-volume path.

### 3. Trampoline through the C shim

All libqalculate access happens through `calc_shim_*` in `calc/calc_shim.cc`.

- `calc/calc_shim.cc` is the only file that includes libqalculate headers. Go code
  never sees a C++ type, exception, `std::string`, or the `Calculator`
  singleton.
- The boundary in `calc_shim.h` is flat C: primitives, pointers, lengths, and
  caller-owned buffers. No C++ types or callbacks cross it.
- Catch every exception at the `extern "C"` boundary (`catch (const
  std::exception&)` and `catch (...)`). No exception may enter Go.
- Initialize the process-wide `Calculator` exactly once
  (`calc_shim_init` + Go `sync.Once`): `new Calculator(true)`,
  `loadGlobalDefinitions()`, `useIntervalArithmetic(false)`. Do not call
  `loadLocalDefinitions`, `loadExchangeRates`, or anything network-facing.
- Output buffers are caller-owned; C++ copies into them and reports lengths.
  Validate capacities before copying. Never return an over-long result.
- Keep C++ shim functions small and readable too (same complexity spirit as
  Go: aim well under 10). Extract `configure_*`, `collect_messages`,
  `finish_eval`, `fail` helpers instead of growing `eval_request`.

### 4. Deterministic policy

The answer must depend only on `(expression, options, linked libqalculate
version)`. When adding functionality, preserve every item below:

- Locale ignored (`Calculator(true)`); only bundled global definitions loaded;
  no user definitions, no exchange rates, no network.
- `parse_options.units_enabled = false` and
  `parse_options.limit_implicit_multiplication = true`.
- Interval arithmetic disabled (`useIntervalArithmetic(false)`); ASCII output
  settings (no Unicode signs, `.` decimal, `,` comma, `*` and `/`, lower-case
  base digits, explicit multiplication).
- Warnings and errors returned by libqalculate are fatal. There is no
  "result plus warning" success. The single exception is the unconditional
  `limit() is incomplete and unreliable.` advisory, ignored in
  `collect_messages`; actual limit failures stay fatal (see quirks below).
  The symbolic-integration domain advisory `To avoid division by zero, the
  following must be true: ...` is also ignored so `integrate(1/(1+x^2), x)`
  can return its symbolic antiderivative; `Unable to integrate the
  expression.` remains fatal.
- Empty input and empty results fail. Partial results after timeout are
  discarded.
- `policy.go` rejects nondeterministic/stateful constructs case-insensitively,
  even when quoted (`"now"` still resolves to the `now` variable):
  - randomness: `rand*`, `random`, `montecarlo`
  - wall-clock/date/lunar: `now`, `today`, `tomorrow`, `yesterday`, `uptime`,
    `time*`, `date`, `datetime`, `addDays/Months/Years`, `unix2date`, month/day/
    week/year helpers, `lunarphase*`
  - session state: `ans`, `answer`, `ans1`..`ans10`, `save`, `register`,
    `stack`
  - I/O/external: `load`, `export`, `plot`, `command`
  - ASCII control bytes other than space/tab/LF/CR are rejected outright
    (`co\x01mmand`, `x\x01=7`, `n\x01ow`) because libqalculate strips or absorbs
    them inside names. CR is treated as part of an identifier token, not a
    space, because libqalculate keeps it in names.
  - assignments/definitions: `:=` and `=:` anywhere, and top-level bare
    assignments at a statement start (`x=5`, `a=b`, `y=x^2`, `x=y`, `x==5`,
    `A=[1,2]`, `f()=5`, `x$=5`, ``x`=5``, `x%=5`, `$=0`, `x=5; 2+2`, `2+2; x=5`).
    libqalculate's identifier lexer also accepts `$`, `` ` ``, `%`, and CR, so
    those characters are part of the policy's identifier grammar and banned
    names are checked per `%`-separated segment (`%now`, `now%`, `x%now`).
  - Compound equations remain allowed: `x^2=4`, `2*x=4`, `x+y=1`, `x*y=6`,
    `x+1=2`, `x/(x-1)=2`, and `x=2x`/`x=sin(x)` (a leading built-in unknown
    `x`/`y`/`z`/`n` referenced on the RHS is an equation). Equations with
    unknowns that collapse to boolean 0/1 are rejected in the shim with
    `invalid_expression` instead of returning a misleading numeric result.
- Add new banned names to `policy.go` **and** `TestBlockedExpressions`. Add an
  allowed-syntax test when loosening a rule (see `TestAllowedEquations`).
- `calc_shim.cc` independently calls libqalculate's
  `expression_contains_save_function` before evaluation and returns
  `CALC_SHIM_ERR_BLOCKED` (status 7, mapped to `StatusBlocked`) if the input
  would be rewritten to `save(...)`. This is the final guard for parser edge
  cases the Go scanner cannot mirror exactly; it runs before any state change.
- Add new banned names to `policy.go` **and** `TestBlockedExpressions`. Add an
  allowed-syntax test when loosening a rule.
- Do not enable units, local definitions, exchange rates, plotting, or
  commands "because qalc supports it". They are intentionally out of scope.

### 5. Concurrency and locking

`libqalculate` exposes one process-wide `Calculator` singleton and is not
thread-safe.

- Every eval acquires the package-level `backendMu` before calling
  `calc_shim_eval` and holds it for the whole C call.
- `calc/calc_shim.cc` additionally holds `g_mutex` in `calc_shim_init` and
  `calc_shim_eval`; keep it. Go's mutex is the primary serializer.
- `sync.Once` initialization happens under `backendMu`; do not initialize the
  backend at package load or in `--help`/`version`.
- `Engine` values are safe to share across goroutines. **A `Workspace` is not**;
  each goroutine needs its own. Returned slices alias the workspace.
- Any shared state added to Go or C++ needs a race test. `make race` is
  mandatory; `TestConcurrentEval` exercises shared Engine + per-goroutine
  Workspace.

### 6. Timeouts

Every evaluation is bounded.

- CLI/API defaults: 2000 ms; valid range 1..60000 ms. There is no untimed eval.
- The C++ shim passes the timeout to `calculateAndPrint` and also measures
  monotonic elapsed time around the call. libqalculate may return a partial
  result silently after aborting, so elapsed >= timeout (or a timeout/aborted
  result string) maps to `CALC_SHIM_ERR_TIMEOUT`; partial results are never
  returned.
- Never add a "no timeout" branch or let a timeout return a partial result.
- Keep `TestTimeout` fast (it uses 25 ms) but real (the expression must not
  finish).

### 7. Error handling and exit codes

- Use package-level sentinel errors (`ErrSyntax`, `ErrBlocked`, `ErrTooLarge`,
  `ErrTimeout`, `ErrInvalidArg`, `ErrBackend`, `ErrNilWorkspace`, and option
  validation errors). Do not allocate wrapped errors on the hot path.
- Never panic across Go/C boundaries or on malformed input. Treat every
  expression as untrusted bytes.
- Check all buffer lengths before reslicing; never trust C-reported lengths.
- Handle every error. The only deliberate ignore is the final stderr notice in
  `writeFailureStderr` after stdout already failed, to avoid recursive failure
  handling.
- Exit codes are a contract:

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Evaluation failure (`invalid_expression`, `blocked_expression`, `limit_exceeded`) |
| 2 | Usage error (flags, empty/missing expression, malformed batch/options) |
| 3 | Timeout |
| 4 | Backend init/exception error |
| 5 | I/O error reading stdin or writing stdout |

- Batch exits with the highest per-item exit code (`4 > 3 > 2 > 1`), or `0` if
  every item succeeded. A whole-stream read failure is reported once; a
  stdout write failure is always exit 5.
- JSON-mode errors are JSON objects on **stdout**. Text-mode errors go to
  **stderr** as `calc: <message>`. Help goes to stdout on success.

### 8. JSON contract for agents

- Default format is JSON; one compact object terminated by `\n` per eval or
  batch item. Never print logs, banners, or diagnostics to stdout in JSON mode.
- Field order is part of the observable output because structs are encoded
  directly. Requested order:
  - success: `ok`, optional `id`, `expression`, `result`, optional `parsed`,
    `approximate`, `comparison`, `precision`, `base`, `bits`, `fraction`,
    `angle`, optional `exact`
  - failure: `ok`, optional `id`, optional `expression`, `error{code,message}`,
    `exit_code`
- Keep `json.Encoder.SetEscapeHTML(false)` everywhere; `&` must stay literal.
- `result` is always a string to preserve arbitrary precision.
- Error codes are stable: `invalid_expression`, `blocked_expression`,
  `limit_exceeded`, `timeout`, `usage_error`, `backend_error`, `io_error`.
  Update `classifyError`, tests, README, and this file together if adding one.
- Batch request/response schema: `id` optional and echoed raw, `expr` required,
  `options` optional with `precision`, `timeout_ms`, `base`, `bits`, `fraction`,
  `angle`, `exact`; the same option fields may also appear at the top level
  (nested `options` overrides them). Unknown fields are rejected. Blank input
  lines are skipped.
- `output.go` is the only place that should build response wire structs. Do not
  hand-format JSON with `fmt.Sprintf`.
- The echoed `base` is the `--base` flag. A trailing `to hex` inside the
  expression can override formatting for that result; this caveat is documented
  and tested behavior. Prefer `--base`.
- Schema or field-order changes are breaking API changes; update README and
  exact-JSON tests in `internal/cli/cli_test.go`.

### 9. Limits stay synchronized

- Go constants in `calc/calc.go` and C macros in `calc/calc_shim.h` must match:
  8192 expression bytes, 128 nesting levels, 128 operator-run bytes, 65536
  result bytes, 16384 parsed bytes, 4096 warning bytes.
- `TestShimLimitsMatch` calls `calc_shim_limits` and fails on drift. When
  changing a limit, update Go, C header, C validation messages, README table,
  and tests together. The nesting and operator-run limits exist because
  libqalculate's recursive parser stack-overflows on deeply nested brackets
  (reproducible at ~2674 `[`) and on long consecutive `|` runs (~2500 `|`).
- Never silently truncate a result. Parsed text may be omitted if over 16 KiB;
  that is the only allowed omission.
- Options ranges live in `options.go` and are validated in Go **and** in C
  (`valid_settings`). Keep both.
- Batch limits (`maxBatchItems = 10000`, `maxBatchLineBytes = 1 MiB`) are
  enforced in `batch.go` and tested.

### 10. Testing requirements

Every behavior ships with tests. Minimum expectations:

- Table-driven engine tests for arithmetic, fractions/precision, angles,
  complex numbers, bitwise operations, bases/bit-width formatting, calculus,
  algebra, matrices, and comparisons (`calc_test.go`).
- Error-path tests for syntax warnings, division by zero, empty input, NUL
  bytes, over-long input, over-long result, timeout, nil workspace, invalid
  options.
- Policy tests for every banned category plus assignment/function-definition
  forms, quoted names, and a state-leak check (`TestBlockedStateDoesNotLeak`).
- Determinism repeat test and concurrent eval test.
- `TestZeroAllocs` plus `BenchmarkEval`; do not relax the assertion.
- CLI tests cover exact JSON/field order, no HTML escaping, flags before/after
  expression, stdin, text mode, all usage errors, all exit codes, help,
  version, JSONL batch success/mixed errors/timeout aggregation/limits/global
  flags, and injected I/O failures.
- Option validation/parsing and status/error mapping tables.
- Core and CLI packages stay >= 90% statement coverage (`go test -cover
  ./...`). New branches need tests, not just high aggregate coverage.
- Tests must be deterministic and fast. Use short real timeouts only where
  needed; avoid sleeps and wall-clock assertions.
- Fuzz harnesses live in `calc/fuzz_test.go` (`FuzzEval`, `FuzzEvalWithOptions`,
  `FuzzPolicy`) and `internal/cli/fuzz_test.go` (`FuzzEvalCLI`, `FuzzBatchEval`,
  `FuzzBatchRead`, `FuzzParseCLI`). Keep `go test ./...` green with their seeds,
  and re-run `-fuzz` targets after policy, limit, or shim changes. Do not add
  the generated `testdata/fuzz` corpus to the repository.

### 11. Static checks and cyclomatic complexity

- `gofmt -w .` before finishing; `make fmt-check` must pass.
- `go vet ./...`, `staticcheck ./...`, and `golangci-lint run ./...` must be
  clean when the tools are available. Do not add blanket `//nolint` or
  `//lint:ignore` comments; fix the code.
- **Cyclomatic complexity must be strictly less than 10** (`cc <= 9`) for every
  Go function, including tests. `make cc` runs `gocyclo -over 9 .`, which exits
  nonzero if anything is 10 or higher. Note that gocyclo counts `if`, `for`,
  `case`, `&&`, and `||`.
- Split helpers (`checkEvalJSON`, `checkBatchIdentity`, `checkBatchPayload`,
  `validRange`) instead of growing a function. Table-driven tests are the usual
  way to keep test functions under the limit.
- Keep C++ shim functions small by the same standard; use the existing
  `valid_*`, `configure_*`, `collect_messages`, `finish_eval` helpers.
- Prefer modern Go range loops (`for i := range n`) where they avoid
  `rangeint` diagnostics.
- `go.mod` must require a currently supported, security-patched Go release
  (currently `go 1.27.5`). Do not leave the `go` directive on an EOL version
  such as 1.23: `GOTOOLCHAIN=auto` only upgrades, so an old local toolchain
  would build the module with an unpatched standard library. Bump `go.mod`,
  README prerequisites, and CI together when the supported floor moves.

### 12. Dependencies, licensing, and code style

- The project is licensed `GPL-3.0-or-later`; libqalculate is
  `GPL-2.0-or-later`, MPFR is `LGPL-3.0-or-later`, and GMP is
  `LGPL-3.0-or-later OR GPL-2.0-or-later`. Do not add a dependency with an
  incompatible license or relicense the project under permissive/proprietary
  terms for distributed binaries.
- When adding or upgrading a linked dependency, update
  `THIRD_PARTY_NOTICES.md`, the license texts under `LICENSES/`, and the README
  license section. Do not vendor third-party source into this repository.
- Go standard library only. Adding a third-party Go module requires a strong
  reason; do not add one for flag parsing or JSON.
- Do not add new C/C++ dependencies beyond libqalculate/GMP/MPFR without
  updating build docs and CI assumptions.
- Match surrounding style: small focused functions, comments only where the
  reason is non-obvious (ABI constraints, libqalculate quirks, cgo escape
  behavior, policy intent).
- Do not use cgo in `_test.go` files (Go rejects it). Test C limits through an
  unexported Go helper (`shimLimits`) as `shim_limits_test.go` does.
- Keep `main.go` trivial; all logic belongs in `internal/cli` so it is testable
  without subprocesses. Build via `make build` (`bin/calc`) or `go build .`.

## libqalculate quirks already discovered (do not regress)

- `integrate` in 5.x takes `(integrand, lower, upper, variable)`. The older
  `integrate(f, x)` form returns nonsense (`+∞`). Always document/test the
  four-argument form.
- `calculateAndPrint` can return a partial result after a timeout without an
  error flag (`aborted()` is reset by `stopControl`). The C++ shim detects
  timeout through monotonic elapsed time and timeout result strings.
- Passing `msecs=0` or manually toggling `startControl` around
  `calculateAndPrint` is unsafe because internal abort paths restart control
  state. Keep the library's own timeout argument and the elapsed-time check.
- `x=5`, `x := 5`, `=:` (e.g. `00=:`, `2+2=:1`), `A=[1,2]`, `f()=5`, `x$=5`,
  `x%=5`, and `$=0` are rewritten to `save(...)` by libqalculate. The policy
  scanner must reject them before evaluation. `x=5; x+1` is not a save because
  the unknown appears later, but `x=5; 2+2` is; the scanner checks the rest of
  the expression (outside quotes/comments) for the same built-in unknown.
- ASCII control bytes (`0x01`–`0x1F` except tab/LF/CR, and `0x7F`) are stripped
  or kept in names by libqalculate (`co\x01mmand`, `n\x01ow`, `x\x0b=5`,
  `A\r0=`). Reject them before evaluation. CR is part of the identifier token
  in the policy; `%` is an identifier character and a percent operator separator.
- Deeply nested brackets crash libqalculate (SIGSEGV around 2674 `[`), and long
  consecutive operator runs such as `|` crash it around 2500 characters;
  enforce `MaxNestingDepth = 128` and `MaxOperatorRun = 128` in both Go and the
  C shim.
- Default `--precision` rounds exact integers longer than precision+3 digits
  into scientific notation with `approximate: true`. The shim re-runs
  approximate results with `po.preserve_precision = true` and adopts the result
  only when it is an exact plain integer, so `--precision` still governs
  approximate/decimal output.
- An equation with unknowns and no real solution reduces to numeric `0` with
  `result_is_comparison = false` (e.g. `x^2=-1`). The shim parses the
  expression and rejects such boolean-collapsed comparisons with
  `invalid_expression` ("equation has no real solution" / "equation is true for
  all real values of its unknowns").
- `--bits` only affects base 2 and base 16 output (binary/hex two's complement
  and width); base 8/10/36 ignore it. Base 2 without `--bits` auto-pads in
  byte/word groups.
- `--base` is output-only in this CLI: `eo.parse_options.base` stays decimal.
  Input uses `0x`/`0b`/`0o` prefixes.
- `"now"` and `'now'` resolve to the `now` variable, not a text literal. Scan
  quoted regions in the policy.
- Unknown identifiers become symbols; with limited implicit multiplication they
  stay single quoted symbols instead of splitting into units/variables.
  Warnings from suspicious parses are fatal.
- For radians, set `ANGLE_UNIT_RADIANS` explicitly. `ANGLE_UNIT_NONE` adds
  `rad` units to outputs such as `diff(sin(x), x)` and `atan(1)`.
- `--bits N` sets `po.binary_bits` and enables both two's-complement flags. It
  affects formatting only; libqalculate never wraps arithmetic to N bits, and
  only binary/hex output honors it.
- `comma` is an argument/vector separator: `1,000` is `[1 0]`, not a thousand.
- Stdin input is read through a limit probe so over-limit input is rejected
  rather than truncated into a different expression.
- `limit()` emits an unconditional advisory warning `limit() is incomplete and
  unreliable.` even on success. `collect_messages` ignores only that exact
  message. `valid_limits` parses the expression and checks every `limit` node
  has a variable/symbol as argument 3 (libqalculate otherwise returns the
  function unchanged for wrong-order calls like `limit(sin(x)/x, x, 0)`).
  `Unable to find limit.` and argument/direction warnings remain fatal.
- Default `EvaluationOptions` approximation is `APPROXIMATION_TRY_EXACT`, which
  turns `integrate(1/(1+x^2), 0, 1, x)` into an approximate decimal. The
  `Exact` option (`--exact`, batch `exact: true`) selects
  `APPROXIMATION_EXACT` and yields symbolic `pi/4`, `sqrt(pi)/2`, `sqrt(2)`,
  etc. Keep the default behavior; do not switch the default mode.
- libqalculate can leak a temporary message-suppression level on some
  evaluation paths (e.g. `integrate(x0,%%%%x)`), making the first eval see a
  warning and later evals silently succeed. `reset_temporary_message_stack`
  unwinds leaked levels around every compute/parse call so warnings stay
  deterministic.

## Final checklist for every change

1. Does it preserve determinism and the blocked-feature policy?
2. Does `Engine.Eval` still allocate 0 times (`make bench`, `TestZeroAllocs`)?
3. Are new collections SoA where applicable?
4. Does any new libqalculate access stay inside `calc/calc_shim.cc` with exception
   and buffer checks?
5. Are errors sentinel-based, mapped to stable JSON codes and exit codes?
6. Are tests added for success, failure, limits, and edge cases?
7. Does `make check` pass? Does `make lint` pass if available?
8. Are README, CLAUDE.md, and exact-JSON tests updated for contract changes?
