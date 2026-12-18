package compiler

import (
	"maps"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func (r *REPL) definitionKind(name string) string {
	pkg := r.frame.fn.pkg
	switch {
	case pkg.funcs[name] != nil:
		return "function"
	default:
		return ""
	}
}

// Provisional registration permits self-recursion and ordinary type linking.
// Errors roll back the declaration, and compiled plans are kept only on success.
func (r *REPL) declareFunction(m *machine, decl ast.Function, file, src string) {
	name := decl.Name
	session := r.frame.fn
	pkg := session.pkg
	if name.Text == "_" || core[name.Text] != nil {
		m.fail(name.At, "invalid session function name %q", name.Text)
	}
	if pkg.funcs[name.Text] != nil {
		m.fail(name.At, "duplicate session function %s", name.Text)
	}
	if _, exists := session.imports[name.Text]; exists {
		m.fail(name.At, "function %s conflicts with an import alias", name.Text)
	}
	if _, exists := r.frame.scopes[0][name.Text]; exists {
		m.fail(name.At, "function %s conflicts with a session variable", name.Text)
	}
	r.checkDefinitionLimit(m, name.At, src)
	added := false
	defer func() {
		if !added {
			delete(pkg.funcs, name.Text)
		}
	}()
	fn := m.newFunction(decl, pkg, session.imports, session.importSites, nil)
	pkg.funcs[name.Text] = fn
	m.validateBindings(fn)
	r.keepDefinition(m, file, src)
	added = true
}

func (r *REPL) checkDefinitionLimit(m *machine, at token.Pos, src string) {
	if len(r.definitionSources) >= replDefinitionLimit || r.definitionSourceBytes+len(src) > replDefinitionSourceLimit {
		m.fail(at, "REPL definition limit reached; start a new session")
	}
}

func (r *REPL) keepDefinition(m *machine, file, src string) {
	if r.definitionSources == nil {
		r.definitionSources = make(map[string]string)
	}
	r.definitionSources[file] = src
	r.definitionSourceBytes += len(src)
	replKeepPlans(&r.closures, m.closures)
	replKeepPlans(&r.knownCalls, m.knownCalls)
}

func replKeepPlans[T any](saved *map[*ast.Expr]T, plans map[*ast.Expr]T) {
	if *saved == nil {
		*saved = plans
		return
	}
	maps.Copy(*saved, plans)
}
