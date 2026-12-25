# calc

A deterministic math and bitwise calculator for agents, exposed as one Go
binary with a machine-readable JSON contract. Under the hood it links
[libqalculate](https://qalculate.github.io/) through a small flat-C++
trampoline, so agents get exact arithmetic, arbitrary precision, symbolic
algebra, calculus, linear algebra, complex numbers, and bitwise operators from
one trusted engine.

The project intentionally strips away everything that would make answers
non-deterministic or stateful: no random functions, no wall-clock/date
functions, no unit parsing, no local definition files, no network access, no
currency updates, and no assignments or variable definitions.

## Architecture: one cgo binary

The C++ trampoline is compiled **into the Go binary with cgo**. It is not a
separate shared library loaded at runtime.

- `calc/calc_shim.cc` is compiled into the executable and linked dynamically
  against the system's `libqalculate` (plus GMP/MPFR).
- `libqalculate` is a process-wide singleton and is not safe for concurrent
  use. All access goes through `calc_shim_*` functions and is serialized by a
  Go mutex (and a defensive C++ mutex).
- A separate `.so`/`.dylib` trampoline would add runtime loader and deployment
  failure modes while still requiring the exact same `libqalculate` install.
  A single cgo artifact is simpler for agents to invoke and for operators to
  ship.

```
main.go                        process entry point (os.Exit(cli.Run(...)))
internal/cli/                  argument parsing, JSON/JSONL output, exit codes, batch SoA
calc/calc.go                   cgo declarations, Engine, Workspace, Eval hot path
calc/calc_shim.h .cc           flat C ABI + libqalculate configuration
calc/policy.go                 allocation-free deterministic policy scanner
calc/options.go, calc/status.go options, limits, statuses, sentinel errors
```

`go build .` / `go run .` build and run the binary from the repository root;
`make build` writes `bin/calc`.

## Prerequisites

- Go 1.23 or newer
- A C++17 compiler
- `pkg-config`
- `libqalculate` development headers and libraries (tested with 5.13.1), plus
  GMP and MPFR development files

Examples:

```sh
# macOS (Homebrew)
brew install libqalculate pkg-config

# Debian / Ubuntu
sudo apt-get install -y build-essential pkg-config \
  libqalculate-dev libgmp-dev libmpfr-dev

# Fedora
sudo dnf install -y gcc-c++ pkgconf-pkg-config \
  libqalculate-devel gmp-devel mpfr-devel
```

`pkg-config --modversion libqalculate` should print the installed version.

## Build and test

```sh
make build             # -> bin/calc (version stamped via -ldflags)
make test              # go test ./...
make race              # go test -race ./...
make vet               # go vet ./...
make staticcheck       # staticcheck ./...
make cc                # gocyclo -over 9 .   (cyclomatic complexity < 10)
make bench             # allocation benchmark; expect 0 B/op, 0 allocs/op
make check             # fmt-check + vet + staticcheck + cc + test + race
```

`make staticcheck` needs `staticcheck` and `make cc` needs `gocyclo`:

```sh
go install honnef.co/go/tools/cmd/staticcheck@latest
go install github.com/fzipp/gocyclo/cmd/gocyclo@latest
```

## Usage

```text
calc [flags] <expression...>        Evaluate an expression (implicit eval)
calc eval [flags] <expression...>   Evaluate an expression
calc eval [flags] -                 Read one expression from stdin
calc batch [flags]                  Read JSONL requests from stdin (JSONL out)
calc version [--format json|text]   Version information
calc help                           Help
```

Flags may appear before or after the expression. Use `--` if an expression
argument begins with `--`; a negative number such as `-5+3` needs no special
handling because single-dash tokens are treated as expressions.

| Flag | Values | Default | Meaning |
| --- | --- | --- | --- |
| `--precision N` | 1..4096 | 32 | Significant digits |
| `--timeout-ms N` | 1..60000 | 2000 | Hard timeout per expression |
| `--base N` | 2..36 | 10 | Output base (input accepts `0x`, `0b`, `0o`) |
| `--bits N` | 0, 1..4096 | 0 | Display width and two's-complement formatting |
| `--fraction MODE` | `auto`, `decimal`, `rational` | `auto` | Rational/decimal rendering |
| `--angle MODE` | `rad`, `deg`, `grad` | `rad` | Default trigonometric unit |
| `--format FORMAT` | `json`, `text` | `json` | Output format (batch is JSONL only) |
| `-h`, `--help` | | | Show help |
| `--version` | | | Print version information |

`--base` affects formatting **only**; it does not change how unprefixed input
numbers are parsed. Use `0xFF` / `0b1010` / `0o77` for non-decimal literals.

### Examples

```sh
$ bin/calc "2 + 2"
{"ok":true,"expression":"2 + 2","result":"4","parsed":"2 + 2","approximate":false,"comparison":false,"precision":32,"base":10,"bits":0,"fraction":"auto","angle":"rad"}

$ bin/calc "2^100"
# result: "1267650600228229401496703205376"

$ bin/calc "1/3"                      # exact fraction by default
# result: "1/3", approximate: false

$ bin/calc --fraction decimal "1/3"
# result: "0.33333333333333333333333333333333", approximate: true

$ bin/calc --fraction rational "0.1 + 0.2"
# result: "3/10"

$ bin/calc "integrate(x^2, 0, 1, x)"
# result: "1/3"

$ bin/calc "diff(sin(x), x)"
# result: "cos(x)"

$ bin/calc "solve(x^2 = 4, x)"
# result: "[2 -2]"

$ bin/calc "factor(x^2 - 1)"
# result: "[x+1 x-1]"

$ bin/calc "det([[1,2],[3,4]])"
# result: "-2"

$ bin/calc --angle deg "sin(90)"
# result: "1"

$ bin/calc --base 16 --bits 64 "(~0xFF) & 0xFFFFFFFFFFFFFFFF"
# result: "0xffffffffffffff00"
```

### libqalculate syntax notes

- `^` is exponentiation. Bitwise XOR is the word `xor` (`5 xor 3` -> `6`),
  **not** `^`. Bitwise operators are `&`, `|`, `xor`, `~`, `<<`, `>>`.
- In libqalculate 5.x the integration signature is
  `integrate(integrand, lower, upper, variable)`:
  `integrate(x^2, 0, 1, x)`. Always provide all four arguments.
- `factor(...)` is a function; the expansion command is the prefix form
  `expand (x+1)^3` (with a space), which returns `x^3+3*x^2+3*x+1`.
- Equations are solved with `solve(x^2=4, x)`. A bare symbolic equation such as
  `x^2=4` also works; simple assignments (`x=5`) are blocked.
- Implicit multiplication is limited to avoid typo-driven nonsense: `2x`,
  `2pi`, `x y`, and `(x+1)(x-1)` work, but a multi-letter token such as `xy` is
  one symbol named `xy`, not `x*y`. Write `x*y` when you mean the product.
- Units are disabled. Use plain numeric quantities; `50% * 200` works, while
  `50% of 200` and `5 m + 20 cm` are not unit conversions.
- A trailing `to` conversion such as `255 to hex` is still honored by
  libqalculate, but it overrides formatting for that result without changing
  the echoed `base` field. Prefer `--base 16`.
- Output is deliberately plain ASCII: `.` decimal point, `,` argument
  separator, `*` and `/` operators, lower-case base digits.

## JSON output contract

Default output is exactly one compact JSON object on stdout, terminated by
`\n`. `stderr` stays empty in JSON mode. HTML escaping is disabled so `&` and
similar characters remain readable.

### Success

```json
{"ok":true,"expression":"0xFF & 0x0F","result":"15","parsed":"255 & 15","approximate":false,"comparison":false,"precision":32,"base":10,"bits":0,"fraction":"auto","angle":"rad"}
```

| Field | Type | Meaning |
| --- | --- | --- |
| `ok` | bool | Always `true` on success |
| `id` | any JSON value | Present only in batch responses when the request supplied `id` |
| `expression` | string | Trimmed expression that was evaluated |
| `result` | string | Formatted result from libqalculate |
| `parsed` | string | How libqalculate parsed the input; omitted if empty or larger than 16 KiB |
| `approximate` | bool | True when the printed result is rounded/approximate |
| `comparison` | bool | True when the result is an unresolved comparison/equation |
| `precision` | int | Precision used for this evaluation |
| `base` | int | Output base flag used (see the `to hex` caveat above) |
| `bits` | int | Fixed-width display flag used (`0` = auto) |
| `fraction` | string | `auto`, `decimal`, or `rational` |
| `angle` | string | `rad`, `deg`, or `grad` |

`result` and `parsed` are strings, not numbers, so exact integers and
arbitrary-precision values never lose precision in JSON parsers.

### Failure

```json
{"ok":false,"expression":"now","error":{"code":"blocked_expression","message":"blocked: nondeterministic or stateful construct \"now\" is disabled"},"exit_code":1}
```

`expression` and `id` are omitted when unavailable. `error.code` is stable;
`error.message` is human-readable and may contain libqalculate's diagnostic.
`exit_code` mirrors the process exit code so batch consumers can inspect it
per item.

| `error.code` | Exit | When |
| --- | --- | --- |
| `invalid_expression` | 1 | Parse error, warning from libqalculate, division by zero, no result |
| `blocked_expression` | 1 | Expression uses a disabled nondeterministic/stateful construct or assignment |
| `limit_exceeded` | 1 | Expression > 8192 bytes or result > 65536 bytes |
| `timeout` | 3 | Deadline hit; partial results are discarded |
| `usage_error` | 2 | Bad flags, missing/empty expression, invalid batch request/options |
| `backend_error` | 4 | libqalculate init failure or internal exception |
| `io_error` | 5 | Failed to read stdin or write stdout |

Process exit codes are `0` success, `1` evaluation failure, `2` usage error,
`3` timeout, `4` backend error, `5` I/O error.

### Text mode

`--format text` prints only `result\n` on stdout for successes and
`calc: <message>\n` on stderr for failures. It is intended for humans and shell
pipelines; agents should use JSON.

## Batch mode (JSONL + SoA)

`calc batch` reads one JSON object per line from stdin and writes one response
line per non-blank input line, in the same order. Blank/whitespace-only lines
are skipped. Batch always emits JSONL; `--format text` is rejected.

Request:

```json
{"id":"a","expr":"0xFF & 0x0F","options":{"base":16}}
{"id":2,"expr":"integrate(x^2, 0, 1, x)"}
{"expr":"1/3","options":{"fraction":"decimal","precision":10}}
```

- `expr` is required and must be non-empty after trimming.
- `id` is optional; any JSON value is echoed back unchanged.
- `options` is optional and may override `precision`, `timeout_ms`, `base`,
  `bits`, `fraction`, and `angle`. Global CLI flags provide the defaults.
- Unknown fields are rejected (line-level `usage_error`).
- Limits: 10,000 requests per batch, 1 MiB per input line. Exceeding either is
  a top-level `usage_error` and nothing is evaluated.

Each response uses the single-evaluation schema, plus `id` after `ok`. A bad
line produces an error object and the batch continues with the next line.
Exit code is `0` if every item succeeded; otherwise it is the highest per-item
exit code (`4` backend > `3` timeout > `2` usage > `1` evaluation). A failure
to read the whole stream is reported once with exit `5`.

Internally the batch is a structure-of-arrays (`batchJobs`):
`ids []json.RawMessage`, `exprs []string`, `opts []calc.Options`, and
`errs []error` are parallel slices, one slot per item.

## Determinism policy

Evaluation is deterministic for the same input, options, and linked
libqalculate version:

- `Calculator(true)` ignores locale settings. Only the bundled
  `loadGlobalDefinitions()` data is loaded; local `~/.qalculate` definitions
  and exchange rates are never loaded, and no network access is performed.
- Unit parsing is disabled and implicit multiplication is limited, so
  misspellings become symbols instead of accidental unit products.
- Interval arithmetic is disabled; approximate reals print as rounded decimals.
- Warnings and errors from libqalculate are fatal. The command never returns a
  result alongside a warning.
- Empty expressions and expressions that produce no result are rejected.
- A timeout discards the partial result and returns `timeout`.
- The following are blocked before libqalculate sees them, case-insensitively,
  including inside quotes (because `"now"` still resolves to the `now`
  variable):
  - Random: `rand`, `randnorm`, `randpoisson`, `randuniform`, `randbetween`,
    `randexp`, `randrayleigh`, `random`, `montecarlo`
  - Time/date: `now`, `today`, `tomorrow`, `yesterday`, `uptime`, `time`,
    `timestamp`, `date`, `datetime`, `timevalue`, `stamptodate`,
    `unix2date`, `addtime`, `addmonths`, `adddays`, `addyears`,
    `lunarphase`, `nextlunarphase`, `month`, `weekday`, `week`, `yearday`,
    `yearfrac`, `ymd`, `daysinmonth`, `day`, `days`, `year`
  - Session state: `ans`, `answer`, `ans1`..`ans10`, `save`, `register`,
    `stack`
  - File/plot/external: `load`, `export`, `plot`, `command`
  - Assignments/definitions: `x=5`, `x = 5`, `x := 5`, `A=[1,2]`, `f()=5`,
    multi-statement forms such as `x=5; 2+2`
- Use `solve(x=5, x)` for an equation; compound equations such as `x^2=4` are
  allowed. Any warning from libqalculate (for example from `x+=1`) still fails
  as `invalid_expression`.

## Bitwise semantics

libqalculate works on arbitrary-precision integers. There is no implicit
32-/64-bit wrapping:

- `~x` is `-x-1` (`~0xFF` -> `-256`). Mask explicitly when you need fixed width:
  `(~0xFF) & 0xFFFFFFFFFFFFFFFF`.
- Left shifts can grow without bound; mask after shifting if needed.
- `--bits N` controls **display** only: minimum width and two's-complement
  rendering of negative values, e.g. with `--base 16 --bits 64`:
  `255` -> `0x00000000000000ff`, `~0xFF` -> `0xffffffffffffff00`. It does not
  truncate values that exceed N bits, and it does not change operation width.
- Output base formatting follows libqalculate: base 16 uses `0x`, base 8 uses a
  leading `0`, base 2 is padded/grouped in four-bit groups
  (`--base 2 --bits 8 255` -> `1111 1111`).

## Limits

| Limit | Value | Constant |
| --- | --- | --- |
| Expression bytes | 8192 | `calc.MaxExpressionBytes` / `CALC_SHIM_MAX_EXPR` |
| Result bytes | 65536 | `calc.MaxResultBytes` / `CALC_SHIM_MAX_RESULT` |
| Parsed bytes | 16384 | `calc.MaxParsedBytes` / `CALC_SHIM_MAX_PARSED` |
| Warning/message bytes | 4096 | `calc.MaxWarningBytes` / `CALC_SHIM_MAX_WARNING` |
| Batch requests | 10000 | `maxBatchItems` |
| Batch line bytes | 1 MiB | `maxBatchLineBytes` |
| Timeout | 60000 ms max, 2000 ms default | `calc.MaxTimeoutMS` |
| Precision | 4096 max, 32 default | `calc.MaxPrecision` |

The Go and C limits are cross-checked by `TestShimLimitsMatch`. A result that
does not fit is rejected with `limit_exceeded` (never silently truncated). The
parsed-expression field is omitted if it does not fit; the result still
succeeds.

## Library use

The `calc` package is importable:

```go
package main

import (
	"fmt"

	"github.com/xDarkicex/calc-cli/calc"
)

func main() {
	eng := calc.New()
	ws := calc.NewWorkspace() // one per goroutine; zero value also works
	opts := calc.DefaultOptions()
	res, err := eng.Eval("0xFF & 0x0F", opts, ws)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(res.Result), string(res.Parsed), res.Approximate)
}
```

- `Engine.Eval` allocates nothing on the Go heap after first-use backend
  initialization. `Workspace` owns the fixed output buffers; output metadata
  also lives in `Workspace` so cgo does not promote per-call locals to the
  heap.
- `Result.Result`, `Result.Parsed`, and `Result.Warning` are slices into the
  `Workspace` and remain valid only until the next `Eval` on that workspace.
  Copy them if you need to retain them.
- `Engine` values are safe for concurrent calls (they share a process-wide
  mutex around the libqalculate singleton). `Workspace` is not safe for
  concurrent use, and calls are serialized even across different engines.

## License

`calc` is licensed under the **GNU General Public License, version 3.0 or
later** (`GPL-3.0-or-later`). See [LICENSE](LICENSE).

This project links `libqalculate`, which is `GPL-2.0-or-later`. Because the
linked binary is a combined work, it must be distributed under GPL-compatible
terms. `GPL-3.0-or-later` is compatible with libqalculate's "version 2 or
later" terms and with the other linked libraries, including MPFR
(`LGPL-3.0-or-later`) and GMP (`LGPL-3.0-or-later OR GPL-2.0-or-later`).
Publishing the source on GitHub under this license is fine; selling is not
required.

- Third-party notices and exact source links: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)
- Included license texts: [LICENSES/GPL-2.0.txt](LICENSES/GPL-2.0.txt) and
  [LICENSES/LGPL-3.0.txt](LICENSES/LGPL-3.0.txt)
- If you publish prebuilt binaries, include the license texts and provide the
  Corresponding Source for the linked GPL/LGPL libraries (or a durable link to
  the exact upstream versions) as described in `THIRD_PARTY_NOTICES.md`.

This is not legal advice; consult counsel for your specific distribution.

## Notes

- This project depends only on the Go standard library; there are no Go module
  dependencies beyond libqalculate and its C/C++ dependencies.
- Development rules and mandatory quality gates live in [CLAUDE.md](CLAUDE.md).
