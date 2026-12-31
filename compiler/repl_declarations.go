package compiler

import (
	"maps"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/parser"
	"github.com/nutria-lang/nutriac/token"
)

func (r *REPL) definitionKind(name string) string {
	pkg := r.frame.fn.pkg
	switch {
	case pkg.funcs[name] != nil:
		return "function"
	case pkg.records[name] != nil:
		return "record"
	case pkg.enums[name] != nil:
		return "enum"
	default:
		return ""
	}
}

// Provisional registration permits self-recursion and ordinary type linking.
// Errors roll back the declaration, and compiled plans are kept only on success.
func (r *REPL) declare(m *machine, submission parser.REPLSubmission, file, src string) {
	if method := submission.Function; method != nil && method.Receiver.Text != "" {
		r.declareMethod(m, *method, file, src)
		return
	}
	var name token.Token
	var kind string
	switch {
	case submission.Function != nil:
		name, kind = submission.Function.Name, "function"
	case submission.Record != nil:
		name, kind = submission.Record.Name, "record"
	case submission.Enum != nil:
		name, kind = submission.Enum.Name, "enum"
	}
	session := r.frame.fn
	pkg := session.pkg
	if name.Text == "_" || core[name.Text] != nil {
		m.fail(name.At, "invalid session %s name %q", kind, name.Text)
	}
	if existing := r.definitionKind(name.Text); existing != "" {
		if existing == kind {
			m.fail(name.At, "duplicate session %s %s", kind, name.Text)
		}
		m.fail(name.At, "%s %s conflicts with a session %s", kind, name.Text, existing)
	}
	if _, exists := session.imports[name.Text]; exists {
		m.fail(name.At, "%s %s conflicts with an import alias", kind, name.Text)
	}
	if _, exists := r.frame.scopes[0][name.Text]; exists {
		m.fail(name.At, "%s %s conflicts with a session variable", kind, name.Text)
	}
	r.checkDefinitionLimit(m, name.At, src)
	added := false
	defer func() {
		if !added {
			delete(pkg.funcs, name.Text)
			delete(pkg.records, name.Text)
			delete(pkg.enums, name.Text)
		}
	}()
	switch kind {
	case "function":
		fn := m.newFunction(*submission.Function, pkg, session.imports, session.importSites, nil)
		pkg.funcs[name.Text] = fn
		m.validateBindings(fn)
	case "record":
		records := []ast.Record{*submission.Record}
		m.registerRecords(pkg, records)
		m.linkRecordContracts(pkg, records, session.imports, nil)
		files := []*ast.Program{{Records: records}}
		m.rejectRequiredRecordCycles(pkg, files)
		if typedJSONEnabled {
			m.finalizeTypedJSONRecords(pkg, files)
		}
	case "enum":
		m.registerEnums(pkg, []ast.Enum{*submission.Enum})
	}
	r.keepDefinition(m, file, src)
	added = true
}

func (r *REPL) declareMethod(m *machine, decl ast.Function, file, src string) {
	r.checkDefinitionLimit(m, decl.Name.At, src)
	session := r.frame.fn
	fn := m.registerMethod(decl, session.pkg, session.imports, session.importSites, nil)
	kind := session.pkg.records[decl.Receiver.Text]
	added := false
	defer func() {
		if !added {
			delete(kind.methods, decl.Name.Text)
		}
	}()
	m.validateBindings(fn)
	r.keepDefinition(m, file, src)
	// Member-call dispatch normally activates with compiled record literals.
	// At the prompt an existing record can predate its first method and
	// that method need not contain any record literal.
	if r.recordLiterals == nil {
		r.recordLiterals = make(map[*ast.Expr]recordLiteralPlan)
	}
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
	replKeepPlans(&r.recordLiterals, m.recordLiterals)
	replKeepPlans(&r.enumValues, m.enumValues)
}

func replKeepPlans[T any](saved *map[*ast.Expr]T, plans map[*ast.Expr]T) {
	if *saved == nil {
		*saved = plans
		return
	}
	maps.Copy(*saved, plans)
}

// The existing declaration plans remain available while evaluating a prompt
// expression. Add only the current submission's keys, without copying the
// session's maps or keeping expressions alive after they finish.
func replTemporaryPlans[T any](saved, plans map[*ast.Expr]T) map[*ast.Expr]T {
	if saved == nil {
		return plans
	}
	maps.Copy(saved, plans)
	return saved
}

func replForgetPlans[T any](saved, plans map[*ast.Expr]T) {
	for expr := range plans {
		delete(saved, expr)
	}
}
