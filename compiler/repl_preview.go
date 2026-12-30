package compiler

import (
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

const (
	replPreviewItems     = 12
	replPreviewDepth     = 4
	replPreviewNodes     = 64
	replPreviewText      = 96   // bytes before quoting
	replPreviewSoftBytes = 1024 // finish the current entry, then elide remaining entries
)

// Preview a bounded prefix of the value. The traversal limit is shared by
// nested collections; a large flat or branching value cannot fill the screen.
type replPreview struct {
	b    strings.Builder
	m    *machine
	at   token.Pos
	left int
	path [replPreviewDepth]any
}

func (m *machine) writeREPLPreview(at token.Pos, v any, marker string) {
	p := replPreview{m: m, at: at, left: replPreviewNodes}
	p.b.WriteString(marker)
	p.value(v, 0)
	p.b.WriteByte('\n')
	m.step(at) // account for the terminating newline, as before
	if m.written+p.b.Len() > 16*sourceLimit {
		m.fail(at, "output size limit exceeded")
	}
	n, err := io.WriteString(m.out, p.b.String())
	m.written += n
	if err != nil {
		m.fail(at, "cannot write output: %v", err)
	}
	if n != p.b.Len() {
		m.fail(at, "could not write complete output")
	}
}

// scalar renders a bounded scalar value without charging execution steps.
// Callers that traverse live values (the REPL) charge separately.
func (p *replPreview) scalar(v any) bool {
	switch x := v.(type) {
	case nil:
		p.b.WriteString("null")
	case bool:
		p.b.WriteString(strconv.FormatBool(x))
	case int64:
		p.b.WriteString(strconv.FormatInt(x, 10))
	case float64:
		p.b.WriteString(floatText(x))
	case string:
		s := previewPrefix(x)
		p.b.WriteString(strconv.Quote(s))
		if len(s) < len(x) {
			p.b.WriteString("...")
		}
	default:
		return false
	}
	return true
}

func (p *replPreview) value(v any, depth int) {
	p.left--
	p.m.step(p.at)
	if p.scalar(v) {
		return
	}
	switch x := v.(type) {
	case *list:
		p.collection(x, depth, "[", "]", x.length(), func(i int) { p.value(x.item(int(i)), depth+1) })
	case *tupleValue:
		p.collection(x, depth, "(", ")", len(x.items), func(i int) { p.value(x.items[i], depth+1) })
	case *ordered:
		p.collection(x, depth, "{", "}", len(x.keys), func(i int) {
			k := x.keys[i]
			p.value(k, depth+1)
			if !x.set {
				p.b.WriteString(": ")
				if p.left > 0 {
					p.value(x.items[k], depth+1)
				} else {
					p.b.WriteString("...")
				}
			}
		})
	case *recordValue:
		p.label(x.kind.name.Text)
		open, close := " {", "}"
		if len(x.values) != 0 {
			open, close = " { ", " }"
		}
		p.collection(x, depth, open, close, len(x.values), func(i int) {
			p.label(x.kind.fields[i].Name.Text)
			p.b.WriteString(": ")
			p.value(x.values[i], depth+1)
		})
	case *enumValue:
		p.label(x.kind.name.Text)
		p.b.WriteByte('.')
		p.label(x.name.Text)
	case *module:
		p.b.WriteString("<package ")
		p.label(x.name)
		p.b.WriteByte('>')
	case *function:
		p.b.WriteString("<function ")
		p.label(x.decl.Name.Text)
		p.b.WriteByte('>')
	case builtin, lineBuiltin, spanBuiltin:
		p.b.WriteString("<builtin>")
	case inputResult:
		// Inspection does not run an ok/err arm or expose an error message.
		if x.failure == nil {
			p.b.WriteString("<result ok>")
		} else {
			p.b.WriteString("<result error: ")
			p.label(x.failure.code)
			p.b.WriteByte('>')
		}
	case halfOpenInterval:
		p.b.WriteString(strconv.FormatInt(x.start, 10) + "..<" + strconv.FormatInt(x.end, 10))
	case interval:
		p.b.WriteString(strconv.FormatInt(x.start, 10) + ".." + strconv.FormatInt(x.end, 10) + ".." + strconv.FormatInt(x.step, 10))
	default:
		p.b.WriteByte('<')
		p.b.WriteString(typeName(v))
		p.b.WriteByte('>')
	}
}

// All identities here are pointers. Track ancestors, not every value seen,
// so a shared list that is not a cycle still renders at each occurrence.
func (p *replPreview) collection(id any, depth int, open, close string, count int, item func(int)) {
	for _, ancestor := range p.path[:depth] {
		if id == ancestor {
			p.b.WriteString("<cycle>")
			return
		}
	}
	if depth < replPreviewDepth {
		p.path[depth] = id
	}
	p.b.WriteString(open)
	for i := 0; i < count; i++ {
		if i > 0 {
			p.b.WriteString(", ")
		}
		if depth == replPreviewDepth || i == replPreviewItems || p.left == 0 || p.b.Len() >= replPreviewSoftBytes {
			p.b.WriteString("...")
			break
		}
		item(i)
	}
	p.b.WriteString(close)
}

func (p *replPreview) label(s string) {
	prefix := previewPrefix(s)
	// Labels can include user-supplied Result codes. Keep them on one line
	// and prevent them from sending terminal control characters.
	quoted := strconv.Quote(prefix)
	p.b.WriteString(quoted[1 : len(quoted)-1])
	if len(prefix) < len(s) {
		p.b.WriteString("...")
	}
}

func previewPrefix(s string) string {
	if len(s) <= replPreviewText {
		return s
	}
	i := replPreviewText
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}
