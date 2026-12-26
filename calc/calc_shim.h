// SPDX-License-Identifier: GPL-3.0-or-later

#ifndef CALC_CLI_CALC_SHIM_H
#define CALC_CLI_CALC_SHIM_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/* Status values. These are part of the Go <-> C ABI and must stay in sync
 * with the Status constants in status.go. */
enum {
	CALC_SHIM_OK = 0,
	CALC_SHIM_ERR_SYNTAX = 1,
	CALC_SHIM_ERR_TIMEOUT = 2,
	CALC_SHIM_ERR_BACKEND = 3,
	CALC_SHIM_ERR_TOO_LARGE = 4,
	CALC_SHIM_ERR_INVALID_ARG = 5,
	CALC_SHIM_ERR_INIT = 6,
	CALC_SHIM_ERR_BLOCKED = 7
};

/* Result flags returned by calc_shim_eval(). */
enum {
	CALC_SHIM_FLAG_APPROXIMATE = 1u << 0,
	CALC_SHIM_FLAG_COMPARISON = 1u << 1
};

/* Fraction display modes. Must match the FractionMode constants in calc.go. */
enum {
	CALC_SHIM_FRACTION_AUTO = 0,
	CALC_SHIM_FRACTION_DECIMAL = 1,
	CALC_SHIM_FRACTION_RATIONAL = 2
};

/* Angle modes. Must match the AngleMode constants in calc.go. */
enum {
	CALC_SHIM_ANGLE_RAD = 0,
	CALC_SHIM_ANGLE_DEG = 1,
	CALC_SHIM_ANGLE_GRAD = 2
};

/* Fixed capacities. Must match the Max* constants in calc.go; the Go test
 * suite compares them through calc_shim_limits(). */
#define CALC_SHIM_MAX_EXPR 8192u
#define CALC_SHIM_MAX_RESULT 65536u
#define CALC_SHIM_MAX_PARSED 16384u
#define CALC_SHIM_MAX_WARNING 4096u
#define CALC_SHIM_MAX_NESTING 128u
#define CALC_SHIM_MAX_OPERATOR_RUN 128u

/* Initialize the process-wide libqalculate Calculator once. The caller must
 * serialize calls (the Go layer holds a process-wide mutex). On failure a
 * human-readable message is written to errbuf (when non-NULL) and
 * CALC_SHIM_ERR_INIT is returned. */
int calc_shim_init(char *errbuf, size_t errcap);

/* Version of the linked libqalculate, e.g. "5.13.1". Static storage. */
const char *calc_shim_backend_version(void);

/* Export the compile-time limits for cross-checking from Go. */
void calc_shim_limits(uint32_t *max_expr, uint32_t *max_result,
		      uint32_t *max_parsed, uint32_t *max_warning,
		      uint32_t *max_nesting, uint32_t *max_op_run);

/* Evaluate one expression through libqalculate.
 *
 * All output buffers are caller-owned and must be non-NULL with positive
 * capacity. On success (CALC_SHIM_OK) result/parsed/warning lengths are
 * written and flags_out receives CALC_SHIM_FLAG_*. On failure the status is
 * non-zero, result_len/parsed_len are zero, and warning holds a message
 * (possibly truncated to warning_cap).
 *
 * No C++ exception is allowed to cross this boundary. */
int calc_shim_eval(const char *expr, size_t expr_len,
		   uint32_t timeout_ms, int32_t precision, int32_t base,
		   int32_t bits, int32_t fraction_mode, int32_t angle_mode,
		   int32_t exact_mode,
		   char *result, size_t result_cap, uint32_t *result_len,
		   char *parsed, size_t parsed_cap, uint32_t *parsed_len,
		   char *warning, size_t warning_cap, uint32_t *warning_len,
		   uint32_t *flags_out);

#ifdef __cplusplus
}
#endif

#endif /* CALC_CLI_CALC_SHIM_H */
