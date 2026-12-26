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
#include <cstdlib>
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
	int32_t exact;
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
	       req.angle <= CALC_SHIM_ANGLE_GRAD &&
	       (req.exact == 0 || req.exact == 1);
}

bool valid_nesting(const EvalRequest &req) {
	int depth = 0;
	for (size_t i = 0; i < req.expr_len; i++) {
		const char b = req.expr[i];
		if (b == '(' || b == '[' || b == '{') {
			depth++;
			if (depth > static_cast<int>(CALC_SHIM_MAX_NESTING)) {
				return false;
			}
		} else if ((b == ')' || b == ']' || b == '}') && depth > 0) {
			depth--;
		}
	}
	return true;
}

bool is_operator_byte(char b) {
	return std::strchr("+-*/^%&|~!<>=?:.,;\\", b) != nullptr;
}

bool valid_operator_run(const EvalRequest &req) {
	uint32_t run = 0;
	for (size_t i = 0; i < req.expr_len; i++) {
		if (!is_operator_byte(req.expr[i])) {
			run = 0;
			continue;
		}
		run++;
		if (run > CALC_SHIM_MAX_OPERATOR_RUN) {
			return false;
		}
	}
	return true;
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

void configure_eval(EvaluationOptions &eo, int32_t angle_mode,
		    int32_t exact_mode) {
	eo.parse_options.units_enabled = false;
	eo.parse_options.limit_implicit_multiplication = true;
	eo.approximation = exact_mode != 0 ? APPROXIMATION_EXACT
					   : APPROXIMATION_TRY_EXACT;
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

bool is_ignored_message(const CalculatorMessage *msg) {
	const std::string text = msg->message();
	if (text == "limit() is incomplete and unreliable.") {
		return true;
	}
	return text.rfind("To avoid division by zero, the following must be "
			  "true:",
			  0) == 0;
}

// libqalculate can leak a temporary message-suppression level on some
// evaluation paths (e.g. malformed integrate/percent input), which makes
// later warnings silently disappear. Unwind any leaked levels so each
// evaluation sees the same messages.
void reset_temporary_message_stack() {
	for (int i = 0; i < 16; i++) {
		g_calculator->endTemporaryStopMessages(false);
	}
}

void collect_messages(Calculator *calc, std::string &out) {
	CalculatorMessage *msg = calc->message();
	while (msg != nullptr) {
		if (msg->type() != MESSAGE_INFORMATION && !is_ignored_message(msg)) {
			if (!out.empty()) {
				out += "; ";
			}
			out += msg->message();
		}
		calc->nextMessage();
		msg = calc->message();
	}
}

char ascii_lower(char c) {
	return (c >= 'A' && c <= 'Z') ? static_cast<char>(c + ('a' - 'A'))
				      : c;
}

bool has_limit_keyword(const EvalRequest &req) {
	const size_t n = 5;
	if (req.expr_len < n) {
		return false;
	}
	for (size_t i = 0; i + n <= req.expr_len; i++) {
		if (ascii_lower(req.expr[i]) == 'l' &&
		    ascii_lower(req.expr[i + 1]) == 'i' &&
		    ascii_lower(req.expr[i + 2]) == 'm' &&
		    ascii_lower(req.expr[i + 3]) == 'i' &&
		    ascii_lower(req.expr[i + 4]) == 't') {
			return true;
		}
	}
	return false;
}

bool validate_limit_call(const MathStructure &call, std::string &message) {
	const MathStructure *variable = call.getChild(3);
	if (variable != nullptr && !variable->isVariable() &&
	    !variable->isSymbolic()) {
		message = "Argument 3, Variable, in limit() must be an unknown "
			  "variable/symbol.";
		return false;
	}
	return true;
}

bool validate_limit_nodes(const MathStructure &m, std::string &message) {
	if (m.isFunction() && m.function() == g_calculator->f_limit &&
	    !validate_limit_call(m, message)) {
		return false;
	}
	for (size_t i = 1; i <= m.size(); i++) {
		const MathStructure *child = m.getChild(i);
		if (child != nullptr && !validate_limit_nodes(*child, message)) {
			return false;
		}
	}
	return true;
}

bool is_save_expression(const EvalRequest &req, const EvaluationOptions &eo) {
	std::string expression(req.expr, req.expr_len);
	reset_temporary_message_stack();
	const bool save = expression_contains_save_function(
		expression, eo.parse_options, false);
	g_calculator->clearMessages();
	reset_temporary_message_stack();
	return save;
}

bool valid_limits(const EvalRequest &req, const EvaluationOptions &eo,
		  std::string &message) {
	if (!has_limit_keyword(req)) {
		return true;
	}
	g_calculator->clearMessages();
	MathStructure parsed = g_calculator->parse(
		std::string(req.expr, req.expr_len), eo.parse_options);
	g_calculator->clearMessages();
	reset_temporary_message_stack();
	return validate_limit_nodes(parsed, message);
}

bool is_timeout_result(Calculator *calc, const std::string &result) {
	return result == "timed out" || result == "aborted" ||
	       result == calc->timedOutString();
}

bool is_plain_integer(const std::string &s) {
	if (s.empty()) {
		return false;
	}
	size_t i = 0;
	if (s[0] == '-' || s[0] == '+') {
		i = 1;
	}
	if (i >= s.size()) {
		return false;
	}
	for (; i < s.size(); i++) {
		if (s[i] < '0' || s[i] > '9') {
			return false;
		}
	}
	return true;
}

bool should_refine_exact(const RunResult &run) {
	return run.approximate && !run.timed_out && run.message.empty() &&
	       !run.result.empty();
}

int remaining_timeout_ms(const std::chrono::steady_clock::time_point &start,
			 uint32_t timeout_ms) {
	const auto limit_us = static_cast<int64_t>(timeout_ms) * 1000;
	const auto elapsed = std::chrono::duration_cast<std::chrono::microseconds>(
		std::chrono::steady_clock::now() - start);
	const int64_t remain_us = limit_us - elapsed.count();
	if (remain_us < 1000) {
		return 0;
	}
	return static_cast<int>(remain_us / 1000);
}

// Exact integers (e.g. 2^128) exceed the default display precision and get
// rounded into scientific notation. Re-run only approximate results with
// preserve_precision and adopt the output only when it is an exact integer,
// so --precision still governs decimal/approximate output.
void refine_exact_result(const EvalRequest &req, const EvaluationOptions &eo,
			 const PrintOptions &po, RunResult &run,
			 const std::chrono::steady_clock::time_point &start) {
	const int remaining = remaining_timeout_ms(start, req.timeout_ms);
	if (remaining <= 0) {
		return;
	}
	PrintOptions exact_po = po;
	bool exact_approximate = false;
	exact_po.is_approximate = &exact_approximate;
	exact_po.preserve_precision = true;
	bool exact_comparison = false;
	std::string exact_parsed;
	g_calculator->clearMessages();
	const std::string exact = g_calculator->calculateAndPrint(
		std::string(req.expr, req.expr_len), remaining, eo, exact_po,
		AUTOMATIC_FRACTION_OFF, AUTOMATIC_APPROXIMATION_OFF,
		&exact_parsed, -1, &exact_comparison, false, 0, TAG_TYPE_HTML);
	const auto elapsed = std::chrono::duration_cast<std::chrono::microseconds>(
		std::chrono::steady_clock::now() - start);
	if (elapsed.count() >= static_cast<int64_t>(req.timeout_ms) * 1000 ||
	    is_timeout_result(g_calculator, exact)) {
		run.timed_out = true;
		return;
	}
	std::string exact_message;
	collect_messages(g_calculator, exact_message);
	reset_temporary_message_stack();
	if (!exact_message.empty() || exact_approximate ||
	    !is_plain_integer(exact)) {
		return;
	}
	run.result = exact;
	run.parsed = exact_parsed;
	run.approximate = false;
}

bool numeric_boolean(const std::string &s, bool *is_true) {
	if (s.empty()) {
		return false;
	}
	char *end = nullptr;
	const double value = std::strtod(s.c_str(), &end);
	if (end == s.c_str()) {
		return false;
	}
	while (*end == ' ' || *end == '\t') {
		end++;
	}
	if (*end != '\0') {
		return false;
	}
	if (value == 0.0) {
		*is_true = false;
		return true;
	}
	if (value == 1.0) {
		*is_true = true;
		return true;
	}
	return false;
}

bool request_has_equals(const EvalRequest &req) {
	return std::memchr(req.expr, '=', req.expr_len) != nullptr;
}

bool relation_structure(const MathStructure &m) {
	return m.isComparison() || m.isLogicalAnd() || m.isLogicalOr() ||
	       m.isLogicalNot();
}

bool comparison_with_unknowns(const EvalRequest &req,
			      const EvaluationOptions &eo) {
	g_calculator->clearMessages();
	MathStructure parsed = g_calculator->parse(
		std::string(req.expr, req.expr_len), eo.parse_options);
	const bool is_equation =
		relation_structure(parsed) && parsed.containsUnknowns();
	g_calculator->clearMessages();
	reset_temporary_message_stack();
	return is_equation;
}

// libqalculate collapses an equation with unknowns and no (real) solution to
// the boolean 0 with result_is_comparison=false. Surface that as an error
// instead of returning a misleading numeric zero/one.
void reject_boolean_equation(const EvalRequest &req,
			     const EvaluationOptions &eo, RunResult &run) {
	if (run.timed_out || !run.message.empty() || run.comparison ||
	    run.result.empty() || !request_has_equals(req)) {
		return;
	}
	bool is_true = false;
	if (!numeric_boolean(run.result, &is_true)) {
		return;
	}
	if (!comparison_with_unknowns(req, eo)) {
		return;
	}
	run.message =
		is_true ? "equation is true for all real values of its unknowns"
			: "equation has no real solution";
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
	reset_temporary_message_stack();
	if (should_refine_exact(run)) {
		refine_exact_result(req, eo, po, run, start);
	}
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
	if (!valid_nesting(req)) {
		return fail(out, CALC_SHIM_ERR_TOO_LARGE,
			    "expression exceeds 128 nesting levels");
	}
	if (!valid_operator_run(req)) {
		return fail(out, CALC_SHIM_ERR_TOO_LARGE,
			    "expression contains an excessive operator run");
	}
	std::lock_guard<std::mutex> lock(g_mutex);
	if (g_calculator == nullptr) {
		return fail(out, CALC_SHIM_ERR_INIT,
			    "libqalculate backend is not initialized");
	}
	reset_temporary_message_stack();
	EvaluationOptions eo;
	configure_eval(eo, req.angle, req.exact);
	bool approximate = false;
	bool comparison = false;
	PrintOptions po;
	configure_print(po, req, &approximate);
	g_calculator->setPrecision(static_cast<int>(req.precision));
	if (is_save_expression(req, eo)) {
		return fail(out, CALC_SHIM_ERR_BLOCKED,
			    "blocked: assignments and variable/function "
			    "definitions are disabled; use solve(...) for "
			    "equations");
	}
	std::string limit_message;
	if (!valid_limits(req, eo, limit_message)) {
		return fail(out, CALC_SHIM_ERR_SYNTAX, limit_message.c_str());
	}
	RunResult run;
	run_calculation(req, eo, po, &approximate, &comparison, run);
	reject_boolean_equation(req, eo, run);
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
				 uint32_t *max_parsed, uint32_t *max_warning,
				 uint32_t *max_nesting, uint32_t *max_op_run) {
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
	if (max_nesting != nullptr) {
		*max_nesting = CALC_SHIM_MAX_NESTING;
	}
	if (max_op_run != nullptr) {
		*max_op_run = CALC_SHIM_MAX_OPERATOR_RUN;
	}
}

extern "C" int calc_shim_eval(const char *expr, size_t expr_len,
			      uint32_t timeout_ms, int32_t precision,
			      int32_t base, int32_t bits, int32_t fraction_mode,
			      int32_t angle_mode, int32_t exact_mode,
			      char *result, size_t result_cap,
			      uint32_t *result_len, char *parsed,
			      size_t parsed_cap, uint32_t *parsed_len,
			      char *warning, size_t warning_cap,
			      uint32_t *warning_len, uint32_t *flags_out) {
	EvalRequest req{expr, expr_len, timeout_ms, precision, base,
			bits, fraction_mode, angle_mode, exact_mode};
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
