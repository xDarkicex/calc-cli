// SPDX-License-Identifier: GPL-3.0-or-later

package calc

import "testing"

func TestShimLimitsMatch(t *testing.T) {
	expr, result, parsed, warning := shimLimits()
	got := [4]uint32{expr, result, parsed, warning}
	want := [4]uint32{MaxExpressionBytes, MaxResultBytes, MaxParsedBytes, MaxWarningBytes}
	if got != want {
		t.Fatalf("shim limits = %v, Go limits = %v", got, want)
	}
}
