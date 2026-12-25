// SPDX-License-Identifier: GPL-3.0-or-later

package calc

import "strings"

const (
	maxIdentLen   = 32
	nulMessage    = "blocked: NUL byte in expression"
	assignmentMsg = "blocked: assignments and variable/function definitions are disabled; use solve(...) for equations"
	blockedPrefix = "blocked: nondeterministic or stateful construct \""
	blockedSuffix = "\" is disabled"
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
	if strings.IndexByte(expr, 0) >= 0 {
		ws.setWarning(nulMessage)
		return ErrBlocked
	}
	depth := 0
	for i := 0; i < len(expr); {
		b := expr[i]
		if isDefineAt(expr, i) {
			return blockAssignment(ws)
		}
		if delta := bracketDelta(b); delta != 0 {
			depth = max(0, depth+delta)
			i++
			continue
		}
		if !isIdentStart(b) {
			i++
			continue
		}
		var lower [maxIdentLen]byte
		end, n := scanIdent(expr, i, &lower)
		if isBannedName(lower[:n]) {
			return blockName(ws, lower[:n])
		}
		if isAssignmentAt(expr, end, depth) || isFunctionDefinitionAt(expr, end, depth) {
			return blockAssignment(ws)
		}
		i = end
	}
	return nil
}

func isDefineAt(expr string, i int) bool {
	return expr[i] == ':' && i+1 < len(expr) && expr[i+1] == '='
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
	return b == '_' || (b >= 'a' && b <= 'z') ||
		(b >= 'A' && b <= 'Z') || b >= 0x80
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

func scanIdent(expr string, start int, lower *[maxIdentLen]byte) (int, int) {
	n := 0
	i := start
	for i < len(expr) && isIdentPart(expr[i]) {
		b := expr[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if n < len(lower) {
			lower[n] = b
			n++
		}
		i++
	}
	return i, n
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
