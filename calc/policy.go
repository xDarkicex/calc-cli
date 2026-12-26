// SPDX-License-Identifier: GPL-3.0-or-later

package calc

import "strings"

const (
	maxIdentLen    = 32
	nulMessage     = "blocked: NUL byte in expression"
	controlMessage = "blocked: control character in expression"
	assignmentMsg  = "blocked: assignments and variable/function definitions are disabled; use solve(...) for equations"
	blockedPrefix  = "blocked: nondeterministic or stateful construct \""
	blockedSuffix  = "\" is disabled"
)

// bannedNames are resolved case-insensitively before libqalculate sees the
// expression. They cover randomness, wall-clock/date APIs, session state,
// external commands, and file/plot I/O. Quoted names are scanned too because
// libqalculate treats "now" as the now variable.
var bannedNames = []string{
	"rand", "randnorm", "randpoisson", "randuniform", "randbetween",
	"randexp", "randrayleigh", "random", "montecarlo",
	"now", "today", "tomorrow", "yesterday", "uptime",
	"time", "timestamp", "date", "datetime", "timevalue", "stamptodate",
	"unix2date", "addtime", "addmonths", "adddays", "addyears",
	"lunarphase", "nextlunarphase", "month", "weekday", "week", "yearday",
	"yearfrac", "ymd", "daysinmonth", "day", "days", "year",
	"ans", "answer", "ans1", "ans2", "ans3", "ans4", "ans5", "ans6",
	"ans7", "ans8", "ans9", "ans10",
	"save", "load", "export", "plot", "stack", "register", "command",
}

func (w *Workspace) appendWarningBytes(p []byte) {
	if w.warnLen >= len(w.warning) {
		return
	}
	n := copy(w.warning[w.warnLen:], p)
	w.warnLen += n
}

// checkPolicy rejects expressions that would make evaluation nondeterministic
// or mutate process/session state. It is allocation-free.
func checkPolicy(expr string, ws *Workspace) error {
	if err := checkPolicyBytes(expr, ws); err != nil {
		return err
	}
	return scanPolicy(expr, ws)
}

// checkPolicyBytes rejects NUL and ASCII control bytes. libqalculate strips
// or accepts several control characters inside identifiers, which would hide
// banned names or assignments from the scanner.
func checkPolicyBytes(expr string, ws *Workspace) error {
	if strings.IndexByte(expr, 0) >= 0 {
		ws.setWarning(nulMessage)
		return ErrBlocked
	}
	if hasControlByte(expr) {
		ws.setWarning(controlMessage)
		return ErrBlocked
	}
	return nil
}

func hasControlByte(expr string) bool {
	for i := 0; i < len(expr); i++ {
		b := expr[i]
		if b < 0x20 && !isAllowedControl(b) {
			return true
		}
		if b == 0x7f {
			return true
		}
	}
	return false
}

func isAllowedControl(b byte) bool {
	return b == '\t' || b == '\n' || b == '\r'
}

func scanPolicy(expr string, ws *Workspace) error {
	depth := 0
	stmtStart := true
	for i := 0; i < len(expr); {
		b := expr[i]
		if isDefinitionAt(expr, i) {
			return blockAssignment(ws)
		}
		if isIdentStart(b) {
			end, err := checkIdentAt(expr, i, depth, stmtStart, ws)
			if err != nil {
				return err
			}
			stmtStart = false
			i = end
			continue
		}
		if delta := bracketDelta(b); delta != 0 {
			if depth == 0 {
				stmtStart = false
			}
			depth = max(0, depth+delta)
			i++
			continue
		}
		if depth == 0 && !isSpace(b) {
			stmtStart = isStatementSep(b)
		}
		i++
	}
	return nil
}

func checkIdentAt(expr string, start, depth int, stmtStart bool, ws *Workspace) (int, error) {
	end := identEnd(expr, start)
	var lower [maxIdentLen]byte
	if n, ok := findBannedSegment(expr, start, end, &lower); ok {
		return end, blockName(ws, lower[:n])
	}
	if depth == 0 && stmtStart && isBlockedAssignment(expr, start, end) {
		return end, blockAssignment(ws)
	}
	return end, nil
}

// findBannedSegment checks each %-separated piece of a token. libqalculate
// parses e.g. "%now" as percent * now, so a percent-joined token must not hide
// a banned name.
func findBannedSegment(expr string, start, end int, lower *[maxIdentLen]byte) (int, bool) {
	segStart := start
	for i := start; i <= end; i++ {
		if i < end && expr[i] != '%' {
			continue
		}
		n := lowercaseSegment(expr[segStart:i], lower)
		if isBannedName(lower[:n]) {
			return n, true
		}
		segStart = i + 1
	}
	return 0, false
}

func lowercaseSegment(seg string, lower *[maxIdentLen]byte) int {
	n := min(len(seg), len(lower))
	for i := 0; i < n; i++ {
		b := seg[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		lower[i] = b
	}
	return n
}

func isBlockedAssignment(expr string, start, end int) bool {
	if isFunctionDefinitionAt(expr, end, 0) {
		return true
	}
	if !isAssignmentAt(expr, end, 0) {
		return false
	}
	return !isUnknownEquation(expr, end, expr[start:end])
}

// isUnknownEquation reports whether libqalculate treats a leading
// "ident = rhs" form as an equation rather than a save() rewrite. Only the
// built-in unknowns x, y, z, and n stay variables; other identifiers become
// quoted symbols that libqalculate saves unconditionally. References inside
// quotes and comments do not count.
func isUnknownEquation(expr string, identEnd int, name string) bool {
	if !isUnknownVariableName(name) {
		return false
	}
	eq := skipSpaces(expr, identEnd)
	if eq >= len(expr) || expr[eq] != '=' {
		return false
	}
	rhs := eq + 1
	if rhs < len(expr) && expr[rhs] == '=' {
		return false
	}
	if rhsHasTopLevelEquals(expr, rhs) {
		return false
	}
	return rhsReferencesIdent(expr, rhs, name)
}

func rhsHasTopLevelEquals(expr string, start int) bool {
	depth := 0
	for i := start; i < len(expr); {
		b := expr[i]
		if b == '"' || b == '\'' {
			i = skipQuoted(expr, i, b)
			continue
		}
		if b == '#' {
			i = skipComment(expr, i)
			continue
		}
		if delta := bracketDelta(b); delta != 0 {
			depth = max(0, depth+delta)
			i++
			continue
		}
		if b == '=' && depth == 0 {
			return true
		}
		i++
	}
	return false
}

func isUnknownVariableName(name string) bool {
	return name == "x" || name == "y" || name == "z" || name == "n"
}

func rhsReferencesIdent(expr string, start int, ident string) bool {
	for i := start; i < len(expr); {
		b := expr[i]
		if b == '"' || b == '\'' {
			i = skipQuoted(expr, i, b)
			continue
		}
		if b == '#' {
			i = skipComment(expr, i)
			continue
		}
		if !isIdentStart(b) {
			i++
			continue
		}
		end := identEnd(expr, i)
		if expr[i:end] == ident {
			return true
		}
		i = end
	}
	return false
}

func skipQuoted(expr string, i int, quote byte) int {
	i++
	for i < len(expr) {
		if expr[i] == '\\' && i+1 < len(expr) {
			i += 2
			continue
		}
		if expr[i] == quote {
			return i + 1
		}
		i++
	}
	return i
}

func skipComment(expr string, i int) int {
	for i < len(expr) && expr[i] != '\n' {
		i++
	}
	return i
}

func isStatementSep(b byte) bool {
	return b == ';' || b == ','
}

// isDefinitionAt matches both ":=" and "=:", which libqalculate can rewrite
// into save(...) even when the left-hand side is not a plain identifier.
func isDefinitionAt(expr string, i int) bool {
	if i+1 >= len(expr) {
		return false
	}
	a, b := expr[i], expr[i+1]
	return (a == ':' && b == '=') || (a == '=' && b == ':')
}

func bracketDelta(b byte) int {
	switch b {
	case '(', '[', '{':
		return 1
	case ')', ']', '}':
		return -1
	default:
		return 0
	}
}

func isAssignmentAt(expr string, i, depth int) bool {
	if depth != 0 {
		return false
	}
	i = skipSpaces(expr, i)
	return i < len(expr) && expr[i] == '='
}

func isFunctionDefinitionAt(expr string, i, depth int) bool {
	if depth != 0 {
		return false
	}
	i = skipSpaces(expr, i)
	if i >= len(expr) || expr[i] != '(' {
		return false
	}
	i = skipSpaces(expr, i+1)
	if i >= len(expr) || expr[i] != ')' {
		return false
	}
	i = skipSpaces(expr, i+1)
	return i < len(expr) && expr[i] == '='
}

func skipSpaces(expr string, i int) int {
	for i < len(expr) && isSpace(expr[i]) {
		i++
	}
	return i
}

func isSpace(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r':
		return true
	default:
		return false
	}
}

func isIdentStart(b byte) bool {
	return b == '_' || b == '$' || b == '`' || b == '%' ||
		(b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b >= 0x80
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9') || b == '\r'
}

func identEnd(expr string, i int) int {
	for i < len(expr) && isIdentPart(expr[i]) {
		i++
	}
	return i
}

func isBannedName(lower []byte) bool {
	for _, name := range bannedNames {
		if len(lower) != len(name) {
			continue
		}
		if equalLower(lower, name) {
			return true
		}
	}
	return false
}

func equalLower(lower []byte, lowerName string) bool {
	for i := range lower {
		if lower[i] != lowerName[i] {
			return false
		}
	}
	return true
}

func blockName(ws *Workspace, name []byte) error {
	ws.setWarning(blockedPrefix)
	ws.appendWarningBytes(name)
	ws.appendWarning(blockedSuffix)
	return ErrBlocked
}

func blockAssignment(ws *Workspace) error {
	ws.setWarning(assignmentMsg)
	return ErrBlocked
}
