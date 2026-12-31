package compiler

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/parser"
	"github.com/nutria-lang/nutriac/token"
)

const (
	REPLInputLimit            = 64 << 10
	replStateLimit            = 16 << 20 // approximate bytes of values reachable from the prompt
	replBindingLimit          = 1024
	replDefinitionLimit       = 128
	replDefinitionSourceLimit = 4 * REPLInputLimit
	replFile                  = "<repl>"
)

// ErrREPLStateLimit is fatal for this session, unlike an ordinary input error.
var ErrREPLStateLimit = errors.New("REPL session exceeded its retained-value limit; start a new session")

// REPL keeps one frame of prompt bindings and a bounded set of separately
// validated definitions. Previously submitted inputs are never replayed.
type REPL struct {
	frame                 frame
	root                  string
	out                   io.Writer
	closed                bool
	definitionSources     map[string]string
	definitionSourceBytes int
	closures              map[*ast.Expr]*closurePlan
	knownCalls            map[*ast.Expr]any
	recordLiterals        map[*ast.Expr]recordLiteralPlan
	enumValues            map[*ast.Expr]*enumValue
}

func NewREPL(root string, out io.Writer) (*REPL, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("REPL root must be a directory")
	}
	return &REPL{root: root, out: out, frame: frame{
		fn:     &function{pkg: &module{name: "repl", funcs: make(map[string]*function)}, imports: make(map[string]*module), importSites: make(map[string]token.Pos)},
		scopes: []map[string]any{make(map[string]any)},
	}}, nil
}

// standardPackages is the only list of importable standard packages.
var standardPackages = []struct {
	path  string
	build func() *module
}{
	{"collections/dict", dictModule},
	{"collections/list", listModule},
	{"collections/set", setModule},
	{"core/result", resultModule},
	{"core/test", testModule},
	{"datetime", datetimeModule},
	{"enc/json", jsonModule},
	{"glob", globModule},
	{"io/text", textModule},
	{"math", mathModule},
	{"net/http", httpModule},
	{"os/cli", cliModule},
	{"os/env", envModule},
	{"random", randomModule},
	{"regex", regexModule},
	{"strconv", strconvModule},
}

func standardModule(path string) *module {
	for _, standard := range standardPackages {
		if standard.path == path {
			return standard.build()
		}
	}
	return nil
}

func (r *REPL) syntaxImports() []ast.Import {
	var imports []ast.Import
	if typedJSONEnabled {
		for alias, mod := range r.frame.fn.imports {
			if mod.name == "json" && mod.native["Decode"] != nil {
				imports = append(imports, ast.Import{Path: "enc/json", Alias: token.Token{Text: alias}})
			}
		}
	}
	return imports
}

// Eval executes one line. Ordinary diagnostics leave completed effects in
// place and permit the next input. Each line gets fresh execution/output
// limits; the retained-value limit applies to the whole session.
func (r *REPL) Eval(src string) error {
	return r.eval(src, false, "", nil)
}

// EvalInteractive uses the same evaluation rules as Eval but marks an
// expression preview so that it is distinct from explicit program output.
// The caller supplies the display marker. If present, beforePreview prepares
// the terminal immediately before a preview is written.
func (r *REPL) EvalInteractive(src, marker string, beforePreview func() error) error {
	return r.eval(src, true, marker, beforePreview)
}

func (r *REPL) eval(src string, interactive bool, marker string, beforePreview func() error) error {
	if r.closed {
		return ErrREPLStateLimit
	}
	origin := token.Pos{File: replFile, Line: 1, Column: 1}
	if len(src) > REPLInputLimit || strings.ContainsAny(src, "\r\n") {
		return &token.Diagnostic{At: origin, Message: "REPL expects one line of at most 64 KiB"}
	}
	stmt, spec, err := parser.ParseREPLLineWithImports(replFile, src, r.syntaxImports())
	if err != nil {
		if d, ok := err.(*token.Diagnostic); ok {
			d.SourceLine = diagnosticLine(src, d.At.Line)
		}
		return err
	}
	return r.evalSubmission(src, replFile, parser.REPLSubmission{Stmt: stmt, Import: spec}, interactive, marker, beforePreview)
}

// SubmitInteractive evaluates a complete terminal submission. An incomplete
// submission returns its diagnostic and makes no changes to session state.
// Eval and EvalInteractive retain the older single-line API for embedders.
func (r *REPL) SubmitInteractive(src, marker string, beforePreview func() error) (incomplete bool, err error) {
	if r.closed {
		return false, ErrREPLStateLimit
	}
	if len(src) > REPLInputLimit {
		return false, &token.Diagnostic{At: token.Pos{File: replFile, Line: 1, Column: 1}, Message: "REPL submission exceeds 64 KiB"}
	}
	// A declaration keeps its virtual source identity so diagnostics in later
	// calls point at the saved body, not at the text that invoked it.
	file := fmt.Sprintf("<repl:%d>", len(r.definitionSources)+1)
	submission, incomplete, err := parser.ParseREPLSubmissionWithImports(file, src, r.syntaxImports())
	if d, ok := err.(*token.Diagnostic); ok {
		d.SourceLine = diagnosticLine(src, d.At.Line)
	}
	if err != nil || incomplete {
		return incomplete, err
	}
	return false, r.evalSubmission(src, file, submission, true, marker, beforePreview)
}

func (r *REPL) evalSubmission(src, file string, submission parser.REPLSubmission, interactive bool, marker string, beforePreview func() error) (err error) {
	stmt, spec := submission.Stmt, submission.Import
	definition := submission.Function != nil || submission.Record != nil || submission.Enum != nil
	if stmt == nil && spec == nil && !definition {
		return nil
	}
	locals := r.frame.scopes[0]
	pkg := r.frame.fn.pkg
	// Keep loaded nil: compact List producers are restricted to loaded
	// scripts until REPL retained-state capacity is representation-independent.
	m := machine{root: r.root, out: r.out, hasEnums: len(pkg.enums) != 0}
	checkRetained := !definition && (stmt == nil || stmt.Kind != "expr" || !replReadOnly(stmt.Value, 0))
	defer func() {
		if v := recover(); v != nil {
			switch d := v.(type) {
			case *token.Diagnostic:
				source := src
				if saved, ok := r.definitionSources[d.At.File]; ok {
					source = saved
				}
				d.SourceLine = diagnosticLine(source, d.At.Line)
				err = d
			default:
				panic(v)
			}
		}
		if checkRetained && !replStateFits(locals, r.frame.fn.imports) {
			r.closed = true
			r.frame = frame{} // release the exhausted session; never replay it
			r.definitionSources, r.closures, r.knownCalls = nil, nil, nil
			r.recordLiterals, r.enumValues = nil, nil
			err = ErrREPLStateLimit
		}
	}()
	if definition {
		r.declare(&m, submission, file, src)
		return nil
	}
	m.closures, m.knownCalls = r.closures, r.knownCalls
	m.recordLiterals, m.enumValues = r.recordLiterals, r.enumValues
	if spec != nil {
		a := spec.Alias
		if existing := r.definitionKind(a.Text); existing != "" {
			m.fail(a.At, "import alias %s conflicts with a session %s", a.Text, existing)
		}
		if len(r.definitionSources) != 0 && core[a.Text] != nil {
			m.fail(a.At, "import alias %s would shadow a builtin used by session functions", a.Text)
		}
		if _, exists := r.frame.fn.imports[a.Text]; exists {
			m.fail(a.At, "duplicate import alias %s", a.Text)
		}
		if _, exists := locals[a.Text]; exists {
			m.fail(a.At, "import alias %s conflicts with a session variable", a.Text)
		}
		if a.Text == "_" || a.Text == "" {
			m.fail(a.At, "import needs a usable alias")
		}
		if len(r.frame.fn.imports) >= replBindingLimit {
			m.fail(a.At, "REPL import limit reached; start a new session")
		}
		if mod := standardModule(spec.Path); mod != nil {
			r.frame.fn.imports[a.Text] = mod
			r.frame.fn.importSites[a.Text] = a.At
		} else {
			panic(&token.Diagnostic{At: a.At, Code: token.UnresolvedImport, Hint: foreignImportHint(spec.Path),
				Message: fmt.Sprintf("the REPL only imports standard-library packages; got %q", spec.Path)})
		}
		return nil
	}

	if stmt.Kind == "let" || stmt.Kind == "assign" {
		name := stmt.Names[0]
		if name.Text != "_" {
			_, declared := locals[name.Text]
			if stmt.Kind == "let" {
				if existing := r.definitionKind(name.Text); existing != "" {
					m.fail(name.At, "binding %q conflicts with a session %s", name.Text, existing)
				}
				if declared {
					m.fail(name.At, "binding %q already exists; use = to reassign it", name.Text)
				}
				if len(locals) >= replBindingLimit {
					m.fail(name.At, "REPL variable limit reached; start a new session")
				}
			} else if !declared && stmt.Op == "" {
				m.fail(name.At, "assignment to undeclared local %q; use let to declare it", name.Text)
			}
		}
	}
	if stmt.Kind == "letTuple" {
		n := len(locals)
		for _, name := range stmt.Names {
			if name.Text != "_" {
				if existing := r.definitionKind(name.Text); existing != "" {
					m.fail(name.At, "binding %q conflicts with a session %s", name.Text, existing)
				}
				n++
			}
		}
		if n > replBindingLimit {
			m.fail(stmt.At, "REPL variable limit reached; start a new session")
		}
	}
	// As in a script, resolve names before evaluating any part of the line.
	visible := make(map[string]token.Pos, len(locals))
	for name := range locals {
		visible[name] = token.Pos{File: file, Line: 1, Column: 1}
	}
	fn := *r.frame.fn
	fn.decl.Body = []ast.Stmt{*stmt}
	check := machine{check: &checkState{}, hasEnums: m.hasEnums}
	check.validateBindingsIn(&fn, visible)
	if len(check.check.diagnostics) != 0 {
		d := check.check.diagnostics[0]
		d.SourceLine = diagnosticLine(src, d.At.Line)
		return d
	}
	if (m.hasEnums || len(pkg.records) != 0 || typedJSONEnabled) && checkRetained {
		// --check-style validation does not lower variants or populate
		// literal plans or static JSON targets. Link this submission in isolation.
		prep := machine{hasEnums: m.hasEnums}
		prep.validateBindingsIn(&fn, visible)
		m.recordLiterals = replTemporaryPlans(r.recordLiterals, prep.recordLiterals)
		m.enumValues = replTemporaryPlans(r.enumValues, prep.enumValues)
		defer replForgetPlans(r.recordLiterals, prep.recordLiterals)
		defer replForgetPlans(r.enumValues, prep.enumValues)
	}
	if stmt.Kind != "expr" {
		// The block owns a new scope slot but uses the same session map.
		m.block(&r.frame, []ast.Stmt{*stmt}, locals)
		return nil
	}
	m.step(stmt.At)
	value := m.eval(&r.frame, stmt.Value)
	// Print may emit zero bytes. Do not preview its null return in the
	// terminal, but preserve the historical behavior of noninteractive Eval.
	if value == nil && (m.written > 0 || interactive && m.printCalled) {
		return nil
	}
	if !interactive {
		m.writeValue(stmt.At, value, true)
		m.write(stmt.At, "\n")
		return nil
	}
	if beforePreview != nil {
		if err := beforePreview(); err != nil {
			m.fail(stmt.At, "cannot write output: %v", err)
		}
	}
	m.writeREPLPreview(stmt.At, value, marker)
	return nil
}

// Only syntax that cannot call user or builtin code can skip the retained-size
// walk. In particular a call nested inside arithmetic is not read-only.
func replReadOnly(e *ast.Expr, depth int) bool {
	if depth == 64 {
		return false
	}
	switch e.Kind {
	case "identifier", "integer", "float", "string", "true", "false", "null":
		return true
	case "unary", "binary", "membership":
		for _, arg := range e.Args {
			if !replReadOnly(arg, depth+1) {
				return false
			}
		}
		return true
	default:
		return false
	}
}
