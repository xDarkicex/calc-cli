// SPDX-License-Identifier: GPL-3.0-or-later

// C++ trampoline for libqalculate.
//
// Everything C++-specific (name mangling, std::string, exceptions, the
// process-wide Calculator singleton) stays on this side of the flat C ABI.
// The Go layer serializes calls with a process-wide mutex.

#include "calc_shim.h"

#include <libqalculate/qalculate.h>

#include <chrono>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <exception>
#include <mutex>
#include <string>

namespace {

std::mutex g_mutex;
Calculator *g_calculator = nullptr;

struct EvalRequest {
	const char *expr;
	size_t expr_len;
	uint32_t timeout_ms;
	int32_t precision;
	int32_t base;
	int32_t bits;
	int32_t fraction;
	int32_t angle;
};

struct EvalOutput {
	char *result;
	size_t result_cap;
	uint32_t *result_len;
	char *parsed;
	size_t parsed_cap;
	uint32_t *parsed_len;
	char *warning;
	size_t warning_cap;
	uint32_t *warning_len;
	uint32_t *flags;
};

struct RunResult {
	std::string result;
	std::string parsed;
	std::string message;
	bool approximate = false;
	bool comparison = false;
	bool timed_out = false;
};

void write_cstr(char *dst, size_t cap, const char *text) {
	if (dst == nullptr || cap == 0) {
		return;
	}
	if (text == nullptr) {
		dst[0] = '\0';
		return;
	}
	size_t n = std::strlen(text);
	if (n >= cap) {
		n = cap - 1;
	}
	std::memcpy(dst, text, n);
	dst[n] = '\0';
}

void write_warning(const EvalOutput &out, const char *text) {
	if (out.warning_len == nullptr) {
		return;
	}
	write_cstr(out.warning, out.warning_cap, text);
	if (out.warning != nullptr && out.warning_cap > 0) {
		*out.warning_len = static_cast<uint32_t>(std::strlen(out.warning));
	} else {
		*out.warning_len = 0;
	}
}

void write_warning_truncated(const EvalOutput &out, const std::string &text) {
	if (out.warning_len == nullptr) {
		return;
	}
	size_t n = text.size();
	if (n > out.warning_cap) {
		n = out.warning_cap;
	}
	if (n > 0 && out.warning != nullptr) {
		std::memcpy(out.warning, text.data(), n);
	}
	*out.warning_len = static_cast<uint32_t>(n);
}

int fail(const EvalOutput &out, int status, const char *message) {
	if (out.result_len != nullptr) {
		*out.result_len = 0;
	}
	if (out.parsed_len != nullptr) {
		*out.parsed_len = 0;
	}
	if (out.flags != nullptr) {
		*out.flags = 0;
	}
	write_warning(out, message);
	return status;
}

bool copy_exact(char *dst, size_t cap, const std::string &src, uint32_t *len) {
	if (src.size() > cap || src.size() > UINT32_MAX) {
		return false;
	}
	if (!src.empty()) {
		std::memcpy(dst, src.data(), src.size());
	}
	*len = static_cast<uint32_t>(src.size());
	return true;
}

bool valid_expression(const EvalRequest &req) {
	return req.expr != nullptr && req.expr_len > 0 &&
	       req.expr_len <= CALC_SHIM_MAX_EXPR;
}

bool valid_settings(const EvalRequest &req) {
	if (req.timeout_ms < 1u || req.timeout_ms > 60000u) {
		return false;
	}
	if (req.precision < 1 || req.precision > 4096) {
		return false;
	}
	if (req.base < 2 || req.base > 36) {
		return false;
	}
	if (req.bits < 0 || req.bits > 4096) {
		return false;
	}
	if (req.fraction < CALC_SHIM_FRACTION_AUTO ||
	    req.fraction > CALC_SHIM_FRACTION_RATIONAL) {
		return false;
	}
	return req.angle >= CALC_SHIM_ANGLE_RAD &&
	       req.angle <= CALC_SHIM_ANGLE_GRAD;
}

bool valid_buffers(const EvalOutput &out) {
	if (out.result == nullptr || out.parsed == nullptr ||
	    out.warning == nullptr) {
		return false;
	}
	if (out.result_len == nullptr || out.parsed_len == nullptr ||
	    out.warning_len == nullptr || out.flags == nullptr) {
		return false;
	}
	return out.result_cap > 0 && out.parsed_cap > 0 && out.warning_cap > 0;
}

void configure_eval(EvaluationOptions &eo, int32_t angle_mode) {
	eo.parse_options.units_enabled = false;
	eo.parse_options.limit_implicit_multiplication = true;
	switch (angle_mode) {
	case CALC_SHIM_ANGLE_DEG:
		eo.parse_options.angle_unit = ANGLE_UNIT_DEGREES;
		break;
	case CALC_SHIM_ANGLE_GRAD:
		eo.parse_options.angle_unit = ANGLE_UNIT_GRADIANS;
		break;
	default:
		eo.parse_options.angle_unit = ANGLE_UNIT_RADIANS;
		break;
	}
}

NumberFractionFormat fraction_format(int32_t mode) {
	switch (mode) {
	case CALC_SHIM_FRACTION_DECIMAL:
		return FRACTION_DECIMAL;
	case CALC_SHIM_FRACTION_RATIONAL:
		return FRACTION_FRACTIONAL;
	default:
		return FRACTION_DECIMAL_EXACT;
	}
}

void configure_print(PrintOptions &po, const EvalRequest &req,
		     bool *approximate) {
	po.use_unicode_signs = false;
	po.spacious = false;
	po.decimalpoint_sign = ".";
	po.comma_sign = ",";
	po.lower_case_numbers = true;
	po.short_multiplication = false;
	po.multiplication_sign = MULTIPLICATION_SIGN_ASTERISK;
	po.division_sign = DIVISION_SIGN_SLASH;
	po.number_fraction_format = fraction_format(req.fraction);
	po.base = req.base;
	po.base_display =
		req.base == 10 ? BASE_DISPLAY_NONE : BASE_DISPLAY_NORMAL;
	po.binary_bits = req.bits > 0 ? static_cast<unsigned int>(req.bits) : 0u;
	const bool twos_complement = req.bits > 0;
	po.twos_complement = twos_complement;
	po.hexadecimal_twos_complement = twos_complement;
	po.is_approximate = approximate;
}

void collect_messages(Calculator *calc, std::string &out) {
	CalculatorMessage *msg = calc->message();
	while (msg != nullptr) {
		if (msg->type() != MESSAGE_INFORMATION) {
			if (!out.empty()) {
				out += "; ";
			}
			out += msg->message();
		}
		calc->nextMessage();
		msg = calc->message();
	}
}

bool is_timeout_result(Calculator *calc, const std::string &result) {
	return result == "timed out" || result == "aborted" ||
	       result == calc->timedOutString();
}

void run_calculation(const EvalRequest &req, const EvaluationOptions &eo,
		     const PrintOptions &po, bool *approximate,
		     bool *comparison, RunResult &run) {
	g_calculator->clearMessages();
	const auto start = std::chrono::steady_clock::now();
	run.result = g_calculator->calculateAndPrint(
		std::string(req.expr, req.expr_len),
		static_cast<int>(req.timeout_ms), eo, po,
		AUTOMATIC_FRACTION_OFF, AUTOMATIC_APPROXIMATION_OFF,
		&run.parsed, -1, comparison, false, 0, TAG_TYPE_HTML);
	const auto elapsed = std::chrono::duration_cast<std::chrono::microseconds>(
		std::chrono::steady_clock::now() - start);
	const auto limit_us =
		static_cast<int64_t>(req.timeout_ms) * 1000;
	run.timed_out = elapsed.count() >= limit_us ||
			is_timeout_result(g_calculator, run.result);
	run.approximate = *approximate;
	run.comparison = *comparison;
	collect_messages(g_calculator, run.message);
}

int finish_eval(const EvalOutput &out, const EvalRequest &req,
		const RunResult &run) {
	if (run.timed_out) {
		char msg[96];
		std::snprintf(msg, sizeof(msg),
			      "calculation timed out after %u ms",
			      static_cast<unsigned int>(req.timeout_ms));
		return fail(out, CALC_SHIM_ERR_TIMEOUT, msg);
	}
	if (!run.message.empty()) {
		*out.result_len = 0;
		*out.parsed_len = 0;
		*out.flags = 0;
		write_warning_truncated(out, run.message);
		return CALC_SHIM_ERR_SYNTAX;
	}
	if (run.result.empty()) {
		return fail(out, CALC_SHIM_ERR_SYNTAX,
			    "expression produced no result");
	}
	if (!copy_exact(out.result, out.result_cap, run.result,
			out.result_len)) {
		return fail(out, CALC_SHIM_ERR_TOO_LARGE,
			    "result exceeds output buffer limit");
	}
	*out.parsed_len = 0;
	if (run.parsed.size() <= out.parsed_cap) {
		copy_exact(out.parsed, out.parsed_cap, run.parsed,
			   out.parsed_len);
	}
	*out.warning_len = 0;
	*out.flags = 0;
	if (run.approximate) {
		*out.flags |= CALC_SHIM_FLAG_APPROXIMATE;
	}
	if (run.comparison) {
		*out.flags |= CALC_SHIM_FLAG_COMPARISON;
	}
	return CALC_SHIM_OK;
}

int eval_request(const EvalRequest &req, const EvalOutput &out) {
	if (req.expr_len > CALC_SHIM_MAX_EXPR) {
		return fail(out, CALC_SHIM_ERR_TOO_LARGE,
			    "expression exceeds 8192-byte limit");
	}
	if (!valid_expression(req) || !valid_settings(req) ||
	    !valid_buffers(out)) {
		return fail(out, CALC_SHIM_ERR_INVALID_ARG,
			    "invalid evaluation request");
	}
	std::lock_guard<std::mutex> lock(g_mutex);
	if (g_calculator == nullptr) {
		return fail(out, CALC_SHIM_ERR_INIT,
			    "libqalculate backend is not initialized");
	}
	EvaluationOptions eo;
	configure_eval(eo, req.angle);
	bool approximate = false;
	bool comparison = false;
	PrintOptions po;
	configure_print(po, req, &approximate);
	g_calculator->setPrecision(static_cast<int>(req.precision));
	RunResult run;
	run_calculation(req, eo, po, &approximate, &comparison, run);
	return finish_eval(out, req, run);
}

int report_exception(const EvalOutput &out, const std::exception &e) {
	char msg[512];
	std::snprintf(msg, sizeof(msg), "evaluation failed: %s", e.what());
	return fail(out, CALC_SHIM_ERR_BACKEND, msg);
}

} // namespace

extern "C" int calc_shim_init(char *errbuf, size_t errcap) {
	std::lock_guard<std::mutex> lock(g_mutex);
	if (g_calculator != nullptr) {
		return CALC_SHIM_OK;
	}
	try {
		Calculator *calc = new Calculator(true);
		if (!calc->loadGlobalDefinitions()) {
			write_cstr(errbuf, errcap,
				   "failed to load libqalculate global definitions "
				   "(check that the libqalculate data files are installed)");
			return CALC_SHIM_ERR_INIT;
		}
		calc->useIntervalArithmetic(false);
		calc->setPrecision(32);
		g_calculator = calc;
		return CALC_SHIM_OK;
	} catch (const std::exception &e) {
		char msg[512];
		std::snprintf(msg, sizeof(msg),
			      "libqalculate initialization failed: %s", e.what());
		write_cstr(errbuf, errcap, msg);
		return CALC_SHIM_ERR_INIT;
	} catch (...) {
		write_cstr(errbuf, errcap,
			   "libqalculate initialization failed: unknown C++ exception");
		return CALC_SHIM_ERR_INIT;
	}
}

extern "C" const char *calc_shim_backend_version(void) {
	static const std::string version =
		std::to_string(QALCULATE_MAJOR_VERSION) + "." +
		std::to_string(QALCULATE_MINOR_VERSION) + "." +
		std::to_string(QALCULATE_MICRO_VERSION);
	return version.c_str();
}

extern "C" void calc_shim_limits(uint32_t *max_expr, uint32_t *max_result,
				 uint32_t *max_parsed, uint32_t *max_warning) {
	if (max_expr != nullptr) {
		*max_expr = CALC_SHIM_MAX_EXPR;
	}
	if (max_result != nullptr) {
		*max_result = CALC_SHIM_MAX_RESULT;
	}
	if (max_parsed != nullptr) {
		*max_parsed = CALC_SHIM_MAX_PARSED;
	}
	if (max_warning != nullptr) {
		*max_warning = CALC_SHIM_MAX_WARNING;
	}
}

extern "C" int calc_shim_eval(const char *expr, size_t expr_len,
			      uint32_t timeout_ms, int32_t precision,
			      int32_t base, int32_t bits, int32_t fraction_mode,
			      int32_t angle_mode, char *result,
			      size_t result_cap, uint32_t *result_len,
			      char *parsed, size_t parsed_cap,
			      uint32_t *parsed_len, char *warning,
			      size_t warning_cap, uint32_t *warning_len,
			      uint32_t *flags_out) {
	EvalRequest req{expr, expr_len, timeout_ms, precision, base,
			bits, fraction_mode, angle_mode};
	EvalOutput out{result, result_cap, result_len, parsed, parsed_cap,
		       parsed_len, warning, warning_cap, warning_len,
		       flags_out};
	if (out.result_len != nullptr) {
		*out.result_len = 0;
	}
	if (out.parsed_len != nullptr) {
		*out.parsed_len = 0;
	}
	if (out.warning_len != nullptr) {
		*out.warning_len = 0;
	}
	if (out.flags != nullptr) {
		*out.flags = 0;
	}
	try {
		return eval_request(req, out);
	} catch (const std::exception &e) {
		return report_exception(out, e);
	} catch (...) {
		return fail(out, CALC_SHIM_ERR_BACKEND,
			    "evaluation failed: unknown C++ exception");
	}
}
