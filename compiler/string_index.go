package compiler

import "unsafe"

// stringIndexCursor remembers one code-point boundary per interpreter.
// Keep the string alive; StringData is used only to compare identity, never
// dereferenced. Pointer plus length makes the hit check constant-time and
// distinguishes strings that share a backing prefix but have different ends.
type stringIndexCursor struct {
	source string
	index  int64
	offset int
}

func (c *stringIndexCursor) at(s string, index int64) (rune, bool) {
	start, remaining := 0, index
	if index >= c.index && len(s) != 0 && len(s) == len(c.source) &&
		unsafe.StringData(s) == unsafe.StringData(c.source) {
		start, remaining = c.offset, index-c.index
	}
	for offset, r := range s[start:] {
		if remaining == 0 {
			c.source, c.index, c.offset = s, index, start+offset
			return r, true
		}
		remaining--
	}
	return 0, false
}
