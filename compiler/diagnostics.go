package compiler

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func diagnosticLine(src string, line int) string {
	if line < 1 {
		return ""
	}
	src = strings.TrimPrefix(src, "\uFEFF")
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	for i := 1; i < line; i++ {
		_, rest, ok := strings.Cut(src, "\n")
		if !ok {
			return ""
		}
		src = rest
	}
	text, _, _ := strings.Cut(src, "\n")
	return text
}

func nameHint(wrong string, visible map[string]token.Pos, fn *function) string {
	if !canSuggest(wrong) {
		return ""
	}
	n := nearName{wrong: wrong}
	for name := range visible {
		n.offer(name)
	}
	for name := range fn.imports {
		n.offer(name)
	}
	for name := range fn.pkg.funcs {
		n.offer(name)
	}
	for name := range core {
		n.offer(name)
	}
	return n.hint()
}

// exportHint offers only what another package can use where e stands: an enum
// name if a member is read from it, and otherwise a function.
func exportHint(e *ast.Expr, pkg *module) string {
	if !canSuggest(e.Text) {
		return ""
	}
	n := nearName{wrong: e.Text}
	if e.StringValue != nil { // Another member access reads from e.
		for name := range pkg.enums {
			if exported(name) {
				n.offer(name)
			}
		}
	} else {
		for name := range pkg.funcs {
			if exported(name) {
				n.offer(name)
			}
		}
		for name := range pkg.native {
			n.offer(name)
		}
	}
	return n.hint()
}

// canSuggest rules out very short and very long names before any scan.
func canSuggest(wrong string) bool {
	n := utf8.RuneCountInString(wrong)
	return n >= 3 && n <= 48
}

// nearName suggests the only candidate one edit from wrong, if there is one.
type nearName struct {
	wrong, best string
	ambiguous   bool
}

func (n *nearName) offer(name string) {
	if name == n.best || len(name) > 192 || !oneEdit([]rune(n.wrong), []rune(name)) {
		return
	}
	if n.best != "" {
		n.ambiguous = true
	} else {
		n.best = name
	}
}

func (n *nearName) hint() string {
	if n.ambiguous || n.best == "" {
		return ""
	}
	return fmt.Sprintf("Did you mean %q?", n.best)
}

func oneEdit(a, b []rune) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if len(a) < len(b) {
		for j := i; j < len(a); j++ {
			if a[j] != b[j+1] {
				return false
			}
		}
		return true
	}
	if i == len(a) {
		return false
	}
	j := i + 1
	if j < len(a) && a[j] != b[j] {
		if a[i] != b[j] || a[j] != b[i] {
			return false
		}
		j++
	}
	for ; j < len(a); j++ {
		if a[j] != b[j] {
			return false
		}
	}
	return true
}
