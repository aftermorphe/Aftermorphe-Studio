package httpapi

import (
	"fmt"
	"strings"
)

// logStr makes a value that may come from a request safe to log: no line
// breaks, so it can't forge extra log lines, and capped in length.
func logStr(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	if len(s) > 500 {
		s = s[:500] + "…"
	}
	return s
}

// logErr is logStr for an error.
func logErr(err error) string {
	if err == nil {
		return ""
	}
	return logStr(err.Error())
}

// logAny is logStr for any value (a recovered panic, say).
func logAny(v any) string { return logStr(fmt.Sprint(v)) }
