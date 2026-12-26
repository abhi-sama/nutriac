//go:build nutria_experimental_jsonpath

package compiler

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

const (
	jpDocumentNodes     = 131072
	jpMatchLimit        = 65536
	jpIntermediateLimit = 262144
	jpBytesLimit        = 8 << 20
)

type jpNothing struct{}
type jpNode struct {
	value any
	path  string
}
type jpEvaluator struct {
	m                     *machine
	at                    token.Pos
	root                  any
	nodes, matches, bytes int
	depth                 int
}

func (e *jpEvaluator) step()            { e.m.step(e.at) }
func (e *jpEvaluator) work(n int)       { e.m.charge(e.at, 1+n/32) }
func (e *jpEvaluator) limit(msg string) { e.m.fail(e.at, "JSONPath: %s", msg) }
func (e *jpEvaluator) reserve(n int) {
	if n < 0 || n > e.bytes {
		e.limit("byte work/materialization limit exceeded")
	}
	e.bytes -= n
	e.work(n)
}
func (e *jpEvaluator) validate(v any, depth int, active map[any]bool) {
	e.step()
	e.nodes++
	if depth > 128 || e.nodes > jpDocumentNodes {
		e.limit("document structure limit exceeded")
	}
	switch x := v.(type) {
	case nil, bool, int64:
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			failInput("invalid_json_value", "JSONPath requires finite numbers")
		}
	case string:
		e.reserve(len(x))
		if !utf8.ValidString(x) {
			failInput("invalid_json_value", "JSONPath requires valid Unicode strings")
		}
	case *list:
		if active[x] {
			failInput("invalid_json_value", "JSONPath cannot query cyclic collections")
		}
		active[x] = true
		for i := 0; i < x.length(); i++ {
			v := x.item(i)
			e.validate(v, depth+1, active)
		}
		delete(active, x)
	case *ordered:
		if x.set {
			failInput("invalid_json_value", "JSONPath cannot query sets")
		}
		if active[x] {
			failInput("invalid_json_value", "JSONPath cannot query cyclic collections")
		}
		active[x] = true
		for _, k := range x.keys {
			s, ok := k.(string)
			if !ok {
				failInput("invalid_json_value", "JSONPath dictionary keys must be strings")
			}
			e.reserve(len(s))
			if !utf8.ValidString(s) {
				failInput("invalid_json_value", "JSONPath requires valid Unicode keys")
			}
			e.validate(x.items[k], depth+1, active)
		}
		delete(active, x)
	default:
		failInput("invalid_json_value", "JSONPath cannot query %s", typeName(v))
	}
}
func (e *jpEvaluator) match() {
	e.step()
	e.matches++
	if e.matches > jpIntermediateLimit {
		e.limit("intermediate match limit exceeded")
	}
}
func (e *jpEvaluator) add(out *[]jpNode, n jpNode) {
	if len(*out) >= jpMatchLimit {
		e.limit("match limit exceeded")
	}
	e.match()
	*out = append(*out, n)
}

// Singular member/index chains require no temporary nodelists. Missing is
// separate from a selected JSON null.
func (e *jpEvaluator) single(p *jsonPath, current any, paths bool) (jpNode, bool) {
	e.step()
	if p.root {
		current = e.root
	}
	n := jpNode{value: current}
	if paths {
		n.path = "$"
	}
	for _, seg := range p.segments {
		e.step()
		s := seg.selectors[0]
		switch s.kind {
		case 'n':
			x, ok := n.value.(*ordered)
			if !ok {
				return jpNode{}, false
			}
			e.reserve(len(s.name))
			v, ok := x.items[s.name]
			if !ok {
				return jpNode{}, false
			}
			e.match()
			n = e.child(n, s.name, v, paths)
		case 'i':
			x, ok := n.value.(*list)
			if !ok {
				return jpNode{}, false
			}
			i := s.index
			if i < 0 {
				i += int64(x.length())
			}
			if i < 0 || i >= int64(x.length()) {
				return jpNode{}, false
			}
			e.match()
			n = e.child(n, int(i), x.item(int(i)), paths)
		}
	}
	return n, true
}
func (e *jpEvaluator) run(p *jsonPath, current any, paths bool) []jpNode {
	if p.singular {
		n, ok := e.single(p, current, paths)
		if !ok {
			return nil
		}
		return []jpNode{n}
	}
	e.step()
	if p.root {
		current = e.root
	}
	root := jpNode{value: current}
	if paths {
		root.path = "$"
	}
	if len(p.segments) == 0 {
		return []jpNode{root}
	}
	nodes := []jpNode{root}
	for _, s := range p.segments {
		var next []jpNode
		for _, n := range nodes {
			if s.descendant {
				e.descend(n, s.selectors, paths, &next)
			} else {
				e.selectAll(n, s.selectors, paths, &next)
			}
		}
		nodes = next
		if len(nodes) == 0 {
			break
		}
	}
	return nodes
}
func (e *jpEvaluator) child(n jpNode, k any, v any, paths bool) jpNode {
	if !paths {
		return jpNode{value: v}
	}
	// Bound the full path before allocation, including escaping expansion.
	switch key := k.(type) {
	case int:
		e.reserve(len(n.path) + 24)
		return jpNode{v, n.path + "[" + strconv.Itoa(key) + "]"}
	case string:
		// Charge the sizing scan first, and the exact escaped path before
		// allocating. Input validation guarantees well-formed UTF-8, so
		// non-ASCII bytes can be copied without decoding or re-encoding.
		e.reserve(len(key))
		escaped := len(key)
		for i := 0; i < len(key); i++ {
			switch c := key[i]; c {
			case '\'', '\\', '\b', '\f', '\n', '\r', '\t':
				escaped++
			default:
				if c < 32 {
					escaped += 5
				}
			}
		}
		size := len(n.path) + 4 + escaped
		e.reserve(size)
		if escaped == len(key) {
			return jpNode{v, n.path + "['" + key + "']"}
		}
		var b strings.Builder
		b.Grow(size)
		b.WriteString(n.path)
		b.WriteString("['")
		for i := 0; i < len(key); i++ {
			r := key[i]
			switch r {
			case '\'':
				b.WriteString("\\'")
			case '\\':
				b.WriteString("\\\\")
			case '\b':
				b.WriteString("\\b")
			case '\f':
				b.WriteString("\\f")
			case '\n':
				b.WriteString("\\n")
			case '\r':
				b.WriteString("\\r")
			case '\t':
				b.WriteString("\\t")
			default:
				if r < 32 {
					const hex = "0123456789abcdef"
					b.WriteString("\\u00")
					b.WriteByte(hex[r>>4])
					b.WriteByte(hex[r&15])
				} else {
					b.WriteByte(r)
				}
			}
		}
		b.WriteString("']")
		return jpNode{v, b.String()}
	}
	panic("JSONPath internal child key")
}
func (e *jpEvaluator) each(n jpNode, paths bool, visit func(jpNode)) {
	switch x := n.value.(type) {
	case *list:
		for i := 0; i < x.length(); i++ {
			v := x.item(i)
			e.step()
			visit(e.child(n, i, v, paths))
		}
	case *ordered:
		for _, k := range x.keys {
			e.reserve(len(k.(string)))
			visit(e.child(n, k, x.items[k], paths))
		}
	}
}
func (e *jpEvaluator) descend(n jpNode, selectors []jpSelector, paths bool, out *[]jpNode) {
	e.step()
	e.depth++
	if e.depth > 256 {
		e.limit("nested descendant evaluation limit exceeded")
	}
	e.selectAll(n, selectors, paths, out)
	e.each(n, paths, func(ch jpNode) { e.descend(ch, selectors, paths, out) })
	e.depth--
}
func (e *jpEvaluator) selectAll(n jpNode, selectors []jpSelector, paths bool, out *[]jpNode) {
	for _, s := range selectors {
		e.step()
		switch s.kind {
		case 'n':
			if x, ok := n.value.(*ordered); ok {
				e.reserve(len(s.name))
				if v, ok := x.items[s.name]; ok {
					e.add(out, e.child(n, s.name, v, paths))
				}
			}
		case 'i':
			if x, ok := n.value.(*list); ok {
				i := s.index
				if i < 0 {
					i += int64(x.length())
				}
				if i >= 0 && i < int64(x.length()) {
					e.add(out, e.child(n, int(i), x.item(int(i)), paths))
				}
			}
		case '*':
			e.each(n, paths, func(ch jpNode) { e.add(out, ch) })
		case ':':
			if x, ok := n.value.(*list); ok && s.step != 0 {
				size := int64(x.length())
				start, end := jpSlice(s, size)
				for i := start; (s.step > 0 && i < end) || (s.step < 0 && i > end); i += s.step {
					e.add(out, e.child(n, int(i), x.item(int(i)), paths))
				}
			}
		case '?':
			// Evaluate the filter without constructing rejected match paths.
			switch x := n.value.(type) {
			case *list:
				for i := 0; i < x.length(); i++ {
					v := x.item(i)
					e.step()
					if e.logical(s.filter, v) {
						e.add(out, e.child(n, i, v, paths))
					}
				}
			case *ordered:
				for _, k := range x.keys {
					e.reserve(len(k.(string)))
					v := x.items[k]
					if e.logical(s.filter, v) {
						e.add(out, e.child(n, k, v, paths))
					}
				}
			}
		}
	}
}
func jpSlice(s jpSelector, n int64) (int64, int64) {
	norm := func(i int64) int64 {
		if i < 0 {
			i += n
		}
		return i
	}
	if s.step > 0 {
		start, end := int64(0), n
		if s.startSet {
			start = max(0, min(n, norm(s.start)))
		}
		if s.endSet {
			end = max(0, min(n, norm(s.end)))
		}
		return start, end
	}
	start, end := n-1, int64(-1)
	if s.startSet {
		start = max(-1, min(n-1, norm(s.start)))
	}
	if s.endSet {
		end = max(-1, min(n-1, norm(s.end)))
	}
	return start, end
}
func (e *jpEvaluator) logical(q *jpExpr, current any) bool {
	e.step()
	switch q.op {
	case "query":
		if q.path.singular {
			_, ok := e.single(q.path, current, false)
			return ok
		}
		return len(e.run(q.path, current, false)) != 0
	case "!":
		return !e.logical(q.left, current)
	case "&&":
		return e.logical(q.left, current) && e.logical(q.right, current)
	case "||":
		return e.logical(q.left, current) || e.logical(q.right, current)
	}
	a, b := e.value(q.left, current), e.value(q.right, current)
	switch q.op {
	case "==":
		return e.equal(a, b)
	case "!=":
		return !e.equal(a, b)
	}
	cmp, ok := e.order(a, b)
	if !ok {
		// RFC <= and >= include structural equality, even when no
		// strict ordering exists (objects, arrays, null, Nothing, Bool).
		return (q.op == "<=" || q.op == ">=") && e.equal(a, b)
	}
	switch q.op {
	case "<":
		return cmp < 0
	case "<=":
		return cmp <= 0
	case ">":
		return cmp > 0
	default:
		return cmp >= 0
	}

}
func (e *jpEvaluator) value(q *jpExpr, current any) any {
	e.step()
	switch q.op {
	case "literal":
		return q.literal
	case "query", "value", "count":
		p := q.path
		if p == nil {
			p = q.left.path
		}
		if p.singular {
			n, ok := e.single(p, current, false)
			if q.op == "count" {
				if ok {
					return int64(1)
				}
				return int64(0)
			}
			if ok {
				return n.value
			}
			return jpNothing{}
		}
		nodes := e.run(p, current, false)
		if q.op == "count" {
			return int64(len(nodes))
		}
		if len(nodes) == 1 {
			return nodes[0].value
		}
	case "length":
		switch x := e.value(q.left, current).(type) {
		case string:
			e.reserve(len(x))
			return int64(utf8.RuneCountInString(x))
		case *list:
			return int64(x.length())
		case *ordered:
			return int64(len(x.keys))
		}
	}
	return jpNothing{}
}
func jpCmp[T ~int64 | ~float64 | ~string](a, b T) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// Never convert the Int to Float: that would round values beyond 2^53.
func jpIntFloat(i int64, f float64) int {
	if f >= 9223372036854775808.0 {
		return -1
	}
	if f < -9223372036854775808.0 {
		return 1
	}
	n := int64(f)
	if c := jpCmp(i, n); c != 0 {
		return c
	}
	return jpCmp(float64(n), f)
}
func (e *jpEvaluator) order(a, b any) (int, bool) {
	switch x := a.(type) {
	case int64:
		switch y := b.(type) {
		case int64:
			return jpCmp(x, y), true
		case float64:
			return jpIntFloat(x, y), true
		}
	case float64:
		switch y := b.(type) {
		case int64:
			return -jpIntFloat(y, x), true
		case float64:
			return jpCmp(x, y), true
		}
	case string:
		if y, ok := b.(string); ok {
			e.reserve(min(len(x), len(y)))
			return strings.Compare(x, y), true
		}
	}
	return 0, false
}
func (e *jpEvaluator) equal(a, b any) bool {
	e.step()
	switch x := a.(type) {
	case nil:
		return b == nil
	case jpNothing:
		_, ok := b.(jpNothing)
		return ok
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case *list:
		y, ok := b.(*list)
		if !ok || x.length() != y.length() {
			return false
		}
		for i := 0; i < x.length(); i++ {
			v := x.item(i)
			if !e.equal(v, y.item(int(i))) {
				return false
			}
		}
		return true
	case *ordered:
		y, ok := b.(*ordered)
		if !ok || len(x.keys) != len(y.keys) {
			return false
		}
		for _, k := range x.keys {
			e.reserve(len(k.(string)))
			v, ok := y.items[k]
			if !ok || !e.equal(x.items[k], v) {
				return false
			}
		}
		return true
	default:
		n, ok := e.order(a, b)
		return ok && n == 0
	}
}
