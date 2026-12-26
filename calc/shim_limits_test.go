// SPDX-License-Identifier: GPL-3.0-or-later

package calc

import "testing"

func TestShimLimitsMatch(t *testing.T) {
	expr, result, parsed, warning, nesting, opRun := shimLimits()
	got := [6]uint32{expr, result, parsed, warning, nesting, opRun}
	want := [6]uint32{
		MaxExpressionBytes,
		MaxResultBytes,
		MaxParsedBytes,
		MaxWarningBytes,
		MaxNestingDepth,
		MaxOperatorRun,
	}
	if got != want {
		t.Fatalf("shim limits = %v, Go limits = %v", got, want)
	}
}
