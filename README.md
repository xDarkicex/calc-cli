<p align="center">
  <img src="assets/banner.svg" alt="calc — deterministic math and bitwise calculator for agents" width="100%">
</p>

<p align="center">
  <strong>Exact math. Verified bitwise. Machine-readable answers for AI agents.</strong><br>
  <sub>libqalculate under the hood · JSON + JSONL · hard timeouts · zero-alloc hot path</sub>
</p>

<table>
  <tr>
    <td align="center" width="33%">
      <img src="assets/icons/exact.svg" width="46" height="46" alt=""><br>
      <strong>Exact by default</strong><br>
      <sub>Rationals, big integers, symbolic algebra, calculus, and matrices.</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/icons/bitwise.svg" width="46" height="46" alt=""><br>
      <strong>Bitwise &amp; bases</strong><br>
      <sub>AND, OR, XOR, shifts, two's complement, hex/oct/bin formatting.</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/icons/deterministic.svg" width="46" height="46" alt=""><br>
      <strong>Deterministic policy</strong><br>
      <sub>Randomness, wall-clock calls, commands, and assignments are blocked.</sub>
    </td>
  </tr>
  <tr>
    <td align="center" width="33%">
      <img src="assets/icons/json.svg" width="46" height="46" alt=""><br>
      <strong>Agent-native JSON</strong><br>
      <sub>Stable schema, typed errors, JSONL batch mode, exact string results.</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/icons/timeout.svg" width="46" height="46" alt=""><br>
      <strong>Hard bounds</strong><br>
      <sub>Per-call timeout and size limits; partial timeout results are discarded.</sub>
    </td>
    <td align="center" width="33%">
      <img src="assets/icons/zeroalloc.svg" width="46" height="46" alt=""><br>
      <strong>Zero-alloc hot path</strong><br>
      <sub>Reusable workspaces; benchmark stays at 0 B/op, 0 allocs/op.</sub>
    </td>
  </tr>
</table>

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

## Use with Claude Code and other agent tool chains

<p align="center">
  <img src="assets/banner-agents.svg" alt="Built for Claude Code and agent tool chains — deterministic math, not a confident guess" width="100%">
</p>

Language models are good at deciding *which* math to perform and unreliable at
performing it in their heads. `calc` is the deterministic oracle you put next
to the model: the agent turns a question into an expression, the binary returns
a policy-checked JSON answer, and the agent uses that answer instead of
guessing. It works with Claude Code through the Bash tool, with any agent
framework that can run a subprocess or call a Go function, and with batch
pipelines over JSONL.

### Claude Code

Build the binary and make it available on `PATH`:

```sh
make build
export PATH="$PWD/bin:$PATH"
calc "2 + 2"
```

Then add a short instruction to the project's `CLAUDE.md` (or your global
instructions) so Claude reaches for the calculator instead of estimating:

```md
## Math checks

Never do arithmetic, symbolic algebra, or bitwise operations in your head.
Run `calc --format json "<expression>"` and use the `result` field.
If `ok` is false, read `error.code` and `error.message`; do not guess
a result from a failed check. Use `calc batch` for several expressions.
```

Claude Code can then run expressions directly through Bash:

```sh
$ calc "integrate(x^2, 0, 1, x)"
{"ok":true,"expression":"integrate(x^2, 0, 1, x)","result":"1/3","parsed":"integrate(x^2, 0, 1)","approximate":false,"comparison":false,"precision":32,"base":10,"bits":0,"fraction":"auto","angle":"rad"}

$ calc --base 16 --bits 64 "(~0xFF) & 0xFFFFFFFFFFFFFFFF"
# {"ok":true,...,"result":"0xffffffffffffff00",...}

$ printf '{"id":"a","expr":"2^100"}\n{"id":"b","expr":"factor(x^2-1)"}\n' | calc batch
```

For multiple checks, prefer `calc batch`: one JSON object per line, options per
item, stable ordering, and a per-item `exit_code`. For a harness that prefers
an in-process API, import the `calc` package and call `Engine.Eval` directly
(see [Library use](#library-use)).

### Other agent tool chains

Any tool-calling agent with shell or subprocess execution can use the same
contract:

- **Claude Code / terminal agents:** run `calc --format json "<expr>"` through
  the shell tool and parse stdout; check the process exit code.
- **OpenAI Agents SDK, LangChain, CrewAI, AutoGen, custom loops:** wrap the
  CLI as a tool whose input is `expr` plus optional `options`, and whose output
  is the JSON object. No session setup, no state to reset.
- **MCP or HTTP bridges:** expose one `eval` method and one `batch` method;
  each call spawns the CLI or holds a Go `Engine`. Output is already schema'd.
- **Go agents:** use the importable `calc` package. `Engine` is safe to share
  across goroutines; give each goroutine its own `Workspace`.

### Why agents get deterministic, correct answers

- **One engine, no token arithmetic.** Every result comes from libqalculate's
  exact rational/integer arithmetic, symbolic CAS, GMP/MPFR precision, and
  bitwise implementation — not from model estimation.
- **A policy gate before evaluation.** Randomness (`rand*`, `montecarlo`),
  wall-clock/date functions (`now`, `today`, `time`, ...), external commands
  (`command`), file/plot I/O, session state (`ans`, `save`, `stack`), and
  assignments (`x=5`, `:=`, `f()=5`) are rejected before libqalculate sees
  them, even when quoted.
- **No silent "almost right" results.** Any libqalculate warning or error is
  fatal. Empty results fail. A timeout returns `timeout` and discards the
  partial result. The `approximate` flag tells the agent when a decimal was
  rounded; `parsed` shows how the input was interpreted.
- **Deterministic by construction.** Locale is ignored, unit parsing is
  disabled, bundled global definitions are the only definitions loaded, local
  `~/.qalculate` files and exchange rates are never read, interval arithmetic
  is disabled, and results depend only on `(expression, options, linked
  libqalculate version)`.
- **No precision loss on the wire.** `result` and `parsed` are always JSON
  strings, so arbitrarily large integers and exact fractions survive JSON
  parsing. Error codes and exit codes are stable and documented.
- **Isolated and bounded.** No assignments or hidden session state, a hard
  timeout on every evaluation, and a process-wide lock around libqalculate so
  concurrent agent calls cannot corrupt each other. `TestDeterministicRepeats`,
  `TestBlockedStateDoesNotLeak`, `TestTimeout`, and the policy tests enforce
  these guarantees.

When an agent receives a failure, it should correct the expression rather than
guess:

| Response | Agent action |
| --- | --- |
| `ok: true`, `approximate: false` | Use `result` directly; it is exact in libqalculate's model. |
| `ok: true`, `approximate: true` | Use `result`, and account for rounding or raise `--precision`. |
| `invalid_expression` | Fix the syntax using `error.message`/`parsed`; retry or report the failure. |
| `blocked_expression` | The construct is intentionally disabled; use `solve(...)` or a supported expression. |
| `timeout` / `limit_exceeded` | Simplify the expression or adjust the bounded options; never reuse a partial result. |
| `usage_error` / `backend_error` | Fix the invocation or surface the infrastructure failure; do not fabricate an answer. |

<sub>Claude and the Claude logo are trademarks of Anthropic, PBC. The starburst
mark in <code>assets/</code> is an illustrative rendering used to identify Claude; this
project is independent and not affiliated with or endorsed by Anthropic.</sub>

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

- Go 1.27.5 or newer. The `go` directive in `go.mod` pins the minimum; with
  the default `GOTOOLCHAIN=auto`, older `go` commands automatically download
  and use Go 1.27.5 instead of building with an EOL toolchain.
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
handling because single-dash tokens are treated as expressions. Subcommands
(`eval`, `batch`, `version`, `help`) are recognized only as the first argument;
`calc --base 16 eval 255` treats `eval` as part of the expression.

| Flag | Values | Default | Meaning |
| --- | --- | --- | --- |
| `--precision N` | 1..4096 | 32 | Significant digits |
| `--timeout-ms N` | 1..60000 | 2000 | Hard timeout per expression |
| `--base N` | 2..36 | 10 | Output base (input accepts `0x`, `0b`, `0o`) |
| `--bits N` | 0, 1..4096 | 0 | Display width and two's-complement formatting (base 2 and 16) |
| `--fraction MODE` | `auto`, `decimal`, `rational` | `auto` | Rational/decimal rendering |
| `--angle MODE` | `rad`, `deg`, `grad` | `rad` | Default trigonometric unit |
| `--exact` | flag | off | Keep exact symbolic results (`APPROXIMATION_EXACT`) instead of falling back to numeric approximation |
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

$ bin/calc --exact --fraction rational "integrate(1/(1+x^2), 0, 1, x)"
# result: "pi/4", approximate: false

$ bin/calc --exact --fraction rational "integrate(exp(-x^2), 0, infinity, x)"
# result: "sqrt(pi)/2", approximate: false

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
- Commas separate arguments/vector elements, not digit groups: `1,000` is the
  vector `[1 0]`, not one thousand. Write `1000`.
- Exact integers are printed exactly even when longer than `--precision`
  (`2^128` is the full 39-digit integer). `--precision` governs approximate
  values and decimal fractions; for example `1.23456789` at precision 5 is
  `1.2346` (`approximate: true`).
- Decimal rounding is half-away-from-zero (for example `1.25` at precision 2
  becomes `1.3`).
- `solve(...)` and bare equations use libqalculate's default real assumptions.
  Equations with unknowns that reduce to a constant truth value are rejected:
  `x^2=-1` and `sin(x)=2` fail with `invalid_expression` and "equation has no
  real solution"; `x+1=x+1` fails as true for all real values. Use
  `sqrt(-1)` / `(-1)^0.5` for complex values.
- `(-8)^(1/3)` returns the principal complex root rather than `-2`.
- The default approximation mode is libqalculate's `TRY_EXACT`: it prefers an
  exact result but falls back to numeric approximation for symbolic integrals
  and radicals. Pass `--exact` (or per-item `"exact": true` in batch, and
  optionally `--fraction rational` for fraction forms) to set
  `APPROXIMATION_EXACT`: `integrate(1/(1+x^2), 0, 1, x)` -> `pi/4`,
  `integrate(exp(-x^2), 0, infinity, x)` -> `sqrt(pi)/2`, `sqrt(2)` ->
  `sqrt(2)`, `pi` -> `pi`. Results then carry `"exact": true` in JSON.
- Indefinite integration that needs a real-variable/domain assumption (for
  example `integrate(1/(1+x^2), x)` -> `pi/2+arctan(x)` under `--exact`) is
  returned as a result; libqalculate's `To avoid division by zero, the
  following must be true: ...` domain advisory is not treated as fatal.
- `limit(expression, value, variable[, direction])` evaluates limits:
  `limit(sin(x)/x, 0, x)` -> `1`, `limit(1/x, 0, x, -1)` -> `-infinity`,
  `limit(1/x, 0, x, 1)` -> `+infinity`. Direction defaults to two-sided (`0`);
  `-1` is left and `+1` is right. An unresolved limit (`limit(1/x, 0, x)`)
  fails with `invalid_expression` / "Unable to find limit." An invalid
  variable argument (`limit(sin(x)/x, x, 0)`) fails with "Argument 3, Variable,
  in limit() must be an unknown variable/symbol."
- Symbolic results can be returned unevaluated (for example `0^0` -> `0^0`,
  `0 mod 0` -> `mod(0,0)`, `(-1)!` -> `factorial(-1)`, or an integral that
  cannot be evaluated). `approximate: false` does not mean the string is a
  decimal number; inspect `result` and `parsed`.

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
| `exact` | bool | Present and `true` when `--exact` / per-item `exact` was enabled |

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
| `invalid_expression` | 1 | Parse error, warning from libqalculate, division by zero, no result, equation with no real solution |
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
{"id":"c","expr":"0.1+0.2","fraction":"rational"}
{"id":"d","expr":"integrate(1/(1+x^2), 0, 1, x)","exact":true,"fraction":"rational"}
{"expr":"1/3","options":{"fraction":"decimal","precision":10}}
```

- `expr` is required and must be non-empty after trimming.
- `id` is optional; any valid UTF-8 JSON value is echoed back unchanged.
- `options` is optional and may override `precision`, `timeout_ms`, `base`,
  `bits`, `fraction`, `angle`, and `exact`. Global CLI flags provide the
  defaults.
- The same option fields (`precision`, `timeout_ms`, `base`, `bits`,
  `fraction`, `angle`, `exact`) may also be placed at the top level of the
  request; fields inside `options` take precedence when both are present.
- Invalid option values produce a line-level `usage_error`; unknown fields are
  rejected.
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
  result alongside a warning. Two advisories are suppressed on success: the
  unconditional `limit() is incomplete and unreliable.` message, and the
  symbolic-integration domain note `To avoid division by zero, the following
  must be true: ...`. Actual limit failures (`Unable to find limit.`, invalid
  direction, invalid variable) and integration failures (`Unable to integrate
  the expression.`) remain fatal.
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
  - ASCII control bytes other than tab/LF/CR are rejected outright because
    libqalculate can strip or absorb them inside names (`co\x01mmand`, `x\x01=7`,
    `n\x01ow`).
  - Assignments/definitions: `x=5`, `x = 5`, `a=b`, `y=x^2`, `x=y`, `x==5`,
    `x := 5`, `x=:`, `A=[1,2]`, `f()=5`, `x$=5`, ``x`=5``, `x%=5`, `$=0`,
    `x=5; 2+2`, and multi-statement forms such as `x=5; 2+2`.
- Compound equations are allowed: `x^2=4`, `2*x=4`, `2x=4`, `x+y=1`,
  `x*y=6`, `x+1=2`, `x/(x-1)=2`, `x=2x`, and `x=sin(x)` (libqalculate treats a
  leading unknown (`x`, `y`, `z`, `n`) as an equation when the same unknown
  appears on the right). Use `solve(x=5, x)` for simple assignments.
- Equations with unknowns that reduce to a constant false/true are rejected
  with `invalid_expression` ("equation has no real solution" / "equation is
  true for all real values of its unknowns"); `1=2` and `2<3` still return
  boolean `0`/`1` because they have no unknowns. Any warning from libqalculate
  (for example from `x+=1`) still fails as `invalid_expression`.

## Bitwise semantics

libqalculate works on arbitrary-precision integers. There is no implicit
32-/64-bit wrapping:

- `~x` is `-x-1` (`~0xFF` -> `-256`). Mask explicitly when you need fixed width:
  `(~0xFF) & 0xFFFFFFFFFFFFFFFF`.
- Left shifts can grow without bound; mask after shifting if needed.
- `--bits N` controls **display** only for base 2 and base 16: minimum width
  and two's-complement rendering of negative values, e.g. with `--base 16
  --bits 64`: `255` -> `0x00000000000000ff`, `~0xFF` ->
  `0xffffffffffffff00`. It does not truncate values that exceed N bits, and it
  does not change operation width. Other bases (8, 10, 36) ignore `--bits`.
- Output base formatting follows libqalculate: base 16 uses `0x`, base 8 uses a
  leading `0`, base 2 is padded/grouped in four-bit groups
  (`--base 2 --bits 8 255` -> `1111 1111`). Without `--bits`, binary output
  auto-pads to byte/word groups (`1` -> `0000 0001`, `255` ->
  `0000 0000 1111 1111`); pass `--bits N` to pin the width.

## Limits

| Limit | Value | Constant |
| --- | --- | --- |
| Expression bytes | 8192 | `calc.MaxExpressionBytes` / `CALC_SHIM_MAX_EXPR` |
| Expression nesting levels | 128 | `calc.MaxNestingDepth` / `CALC_SHIM_MAX_NESTING` |
| Operator-run bytes | 128 | `calc.MaxOperatorRun` / `CALC_SHIM_MAX_OPERATOR_RUN` |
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
succeeds. Stdin input longer than the expression limit is rejected rather than
truncated into a different expression.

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
