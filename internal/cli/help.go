// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import "io"

const shortUsage = "Run 'calc --help' for usage."

const helpText = `calc - deterministic math and bitwise calculator for agents

Usage:
  calc [flags] <expression...>        Evaluate an expression (implicit eval)
  calc eval [flags] <expression...>   Evaluate an expression
  calc eval [flags] -                 Read one expression from stdin
  calc batch [flags]                  Read JSONL requests from stdin (always JSONL out)
  calc version [--format json|text]   Print version information
  calc help                           Show this help

Flags (accepted before or after the expression):
  --precision N       Significant digits, 1..4096 (default 32)
  --timeout-ms N      Hard per-expression timeout, 1..60000 ms (default 2000)
  --base N            Output base, 2..36 (default 10). Input uses 0x/0b/0o prefixes.
  --bits N            Fixed-width/two's-complement formatting for base 2 and 16,
                      0=auto or 1..4096
  --fraction MODE     auto | decimal | rational (default auto)
  --angle MODE        rad | deg | grad (default rad)
  --exact             Exact symbolic mode (keeps pi, sqrt, exact integrals symbolic)
  --format FORMAT     json | text (default json; batch always emits JSONL)
  -h, --help          Show this help
  --version           Print version information
  --                  Stop flag parsing; remaining arguments are the expression

Output:
  The default JSON success object is one line:
    {"ok":true,"expression":"...","result":"...","parsed":"...",
     "approximate":false,"comparison":false,"precision":32,"base":10,
     "bits":0,"fraction":"auto","angle":"rad"}
  Failures are also JSON on stdout:
    {"ok":false,"expression":"...","error":{"code":"invalid_expression",
     "message":"..."},"exit_code":1}

Exit codes:
  0 success            1 evaluation rejected or invalid expression
  2 usage error        3 calculation timed out
  4 backend error      5 I/O error

Large results are rejected with limit_exceeded; see README.md for limits,
determinism policy, and batch JSONL details. Bitwise operators use arbitrary
precision: ~x is -x-1, so mask explicitly (for example
"x & 0xFFFFFFFFFFFFFFFF" for a 64-bit result). --bits only changes output
formatting (width and two's complement display) for base 2 and base 16, not
operation width; other bases ignore it. --exact sets libqalculate's
APPROXIMATION_EXACT mode so symbolic results (pi/4, sqrt(pi)/2) stay exact;
the default tries exact then falls back to a numeric approximation.

Examples:
  calc "2 + 2"
  calc "integrate(x^2, 0, 1, x)"
  calc --exact --fraction rational "integrate(1/(1+x^2), 0, 1, x)"
  calc --base 16 --bits 64 "~0xFF"
  calc --fraction rational "0.1 + 0.2"
  echo '{"id":"a","expr":"2^100"}' | calc batch

Batch request fields (one JSON object per line):
  {"id":"a","expr":"2+2","options":{"precision":32,"timeout_ms":2000,
   "base":10,"bits":0,"fraction":"auto","angle":"rad","exact":false}}
  precision, timeout_ms, base, bits, fraction, angle, and exact may also be
  placed at the top level; fields inside "options" take precedence.
`

// writeHelp prints usage text and returns ExitOK (or ExitIO on a write error).
func writeHelp(stdout io.Writer) int {
	if _, err := io.WriteString(stdout, helpText); err != nil {
		return ExitIO
	}
	return ExitOK
}
