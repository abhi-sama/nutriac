//go:build nutria_experimental_jsonpath

package compiler

import (
	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// The extra bit propagates through call graphs for worker eligibility,
// without altering the public effects or purity report.
type jpEffectSet = uint32

const effectNoParallel effectSet = 1 << 16

// jpDocs extends the enc/json section of standardDocs.
const jpDocs = `
	CompilePath(path: String) // Compile an RFC 9535 JSONPath. A bad path stops the program. | 11/0/0/s
	Query(value, path) List // Return the values that a JSONPath String or compiled path selects. | 22/0/0/?,sP
	QueryPaths(value, path) List // Return a Dict of path and value for each match. | 22/0/0/?,sP
	TryCompilePath(path: String) Result // Compile a JSONPath, or return err invalid_jsonpath. | 11/0/0/s
	TryQuery(value, path) Result // Query, or return err invalid_jsonpath or invalid_json_value. | 22/0/0/?,?
	TryQueryPaths(value, path) Result // Query paths, or return err invalid_jsonpath or invalid_json_value. | 22/0/0/?,?
`

func registerJSONPath(m *module) *module {
	m.native["Query"] = jsonPathQuery(false, false)
	m.native["TryQuery"] = jsonPathQuery(false, true)
	m.native["QueryPaths"] = jsonPathQuery(true, false)
	m.native["TryQueryPaths"] = jsonPathQuery(true, true)
	m.native["CompilePath"] = jsonPathCompile(false)
	m.native["TryCompilePath"] = jsonPathCompile(true)
	return m
}
func jpNative(name string) bool {
	switch name {
	case "json.Query", "json.TryQuery", "json.QueryPaths", "json.TryQueryPaths", "json.CompilePath", "json.TryCompilePath":
		return true
	}
	return false
}
func jpNativeEffect(name string) (effectSet, bool) {
	if jpNative(name) {
		return effectNoParallel, true
	}
	return effectUnknown, false
}
func (*jsonPath) String() string { return "<compiled JSONPath>" }
func jpType(v any) string {
	if _, ok := v.(*jsonPath); ok {
		return "compiled JSONPath"
	}
	return "unknown value"
}
func jpRetained(v any) int {
	if x, ok := v.(*jsonPath); ok {
		return 512 + 128*x.cost
	}
	return 0
}
func (m *machine) compileJSONPath(at token.Pos, s string) *jsonPath {
	if len(s) > jpPathLimit {
		m.fail(at, "JSONPath path exceeds 4096 bytes")
	}
	// Charge the bounded source before parsing or allocating plan nodes.
	m.charge(at, 1+len(s))
	plan, err := parseJSONPath(s)
	if err != nil {
		if err.limit {
			m.fail(at, "%s", err.message)
		}
		failInput("invalid_jsonpath", "%s", err.message)
	}
	m.charge(at, 0)
	return plan
}
func jsonPathCompile(recoverable bool) builtin {
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			m.fail(at, "json.CompilePath expects one String")
		}
		s, ok := args[0].(string)
		if !ok {
			m.fail(at, "json.CompilePath expects a String")
		}
		r := captureInput(func() any { return m.compileJSONPath(at, s) })
		if recoverable {
			return r
		}
		return r.requireValue(m, at)
	}
}
func jsonPathQuery(paths, recoverable bool) builtin {
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 2 {
			m.fail(at, "JSONPath query expects a value and a path")
		}
		r := captureInput(func() any {
			var p *jsonPath
			switch x := args[1].(type) {
			case string:
				p = m.compileJSONPath(at, x)
			case *jsonPath:
				p = x
			default:
				failInput("invalid_jsonpath", "JSONPath query expects a String or compiled path")
			}
			e := jpEvaluator{m: m, at: at, root: args[0], bytes: jpBytesLimit}
			e.validate(e.root, 0, make(map[any]bool))
			matches := e.run(p, e.root, paths)
			e.m.charge(at, len(matches))
			e.reserve(16 * len(matches))
			if paths {
				e.reserve(512 * len(matches)) // bound the per-match Dict and backing map
			}
			out := &list{boxed: make([]any, len(matches))}
			for i, n := range matches {
				e.step()
				if paths {
					d := newOrderedSized(false, 2)
					d.put("path", n.path)
					d.put("value", n.value)
					out.boxed[i] = d
				} else {
					out.boxed[i] = n.value
				}
			}
			return out
		})
		if recoverable {
			return r
		}
		return r.requireValue(m, at)
	}
}
func (m *machine) checkJSONPathLiteral(e *ast.Expr, fn *function, visible map[string]token.Pos) {
	if e.Kind != "call" || len(e.Args) < 2 {
		return
	}
	c := e.Args[0]
	if c.Kind != "member" || len(c.Args) != 1 || c.Args[0].Kind != "identifier" {
		return
	}
	alias := c.Args[0].Text
	if _, shadow := visible[alias]; shadow || fn.ambiguousImports[alias] {
		return
	}
	mod := fn.imports[alias]
	if mod == nil || mod.name != "json" || mod.native[c.Text] == nil || !jpNative("json."+c.Text) {
		return
	}
	// All literal paths are statically checked, even for a Try API.
	n := 2
	if c.Text == "CompilePath" || c.Text == "TryCompilePath" {
		n = 1
	}
	if len(e.Args) != n+1 || e.Args[n].Kind != "string" {
		return
	}
	arg := e.Args[n]
	if _, err := parseJSONPath(arg.Text); err != nil {
		m.report(&token.Diagnostic{At: arg.At, Range: arg.Range, Code: token.InvalidJSONPath, Message: err.message})
	}
}
