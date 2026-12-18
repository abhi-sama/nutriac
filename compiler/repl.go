package compiler

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/parser"
	"github.com/nutria-lang/nutriac/token"
)

const (
	REPLInputLimit   = 64 << 10
	replStateLimit   = 16 << 20 // approximate bytes of values reachable from the prompt
	replBindingLimit = 1024
	replFile         = "<repl>"
)

// ErrREPLStateLimit is fatal for this session, unlike an ordinary input error.
var ErrREPLStateLimit = errors.New("REPL session exceeded its retained-value limit; start a new session")

// REPL keeps a single frame of bindings without retaining source or replaying
// earlier inputs. Like scripts, file-reading built-ins are confined to root.
type REPL struct {
	frame  frame
	root   string
	out    io.Writer
	closed bool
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
		fn:     &function{pkg: &module{}, imports: make(map[string]*module), importSites: make(map[string]token.Pos)},
		scopes: []map[string]any{make(map[string]any)},
	}}, nil
}

func standardModule(path string) *module {
	switch path {
	case "net/http":
		return httpModule()
	case "enc/json":
		return jsonModule()
	case "collections/dict":
		return dictModule()
	case "collections/list":
		return listModule()
	case "collections/set":
		return setModule()
	case "io/text":
		return textModule()
	case "core/test":
		return testModule()
	case "core/result":
		return resultModule()
	case "math":
		return mathModule()
	case "regex":
		return regexModule()
	case "random":
		return randomModule()
	case "glob":
		return globModule()
	case "strconv":
		return strconvModule()
	case "os/cli":
		return cliModule()
	case "os/env":
		return envModule()
	}
	return nil
}

// Eval executes one line. Ordinary diagnostics leave completed effects in
// place and permit the next input. Each line gets fresh execution/output
// limits; the retained-value limit applies to the whole session.
func (r *REPL) Eval(src string) error {
	return r.eval(src, false)
}

// EvalInteractive uses the same evaluation rules as Eval but marks an
// expression preview so that it is distinct from explicit program output.
func (r *REPL) EvalInteractive(src string) error {
	return r.eval(src, true)
}

func (r *REPL) eval(src string, interactive bool) (err error) {
	if r.closed {
		return ErrREPLStateLimit
	}
	origin := token.Pos{File: replFile, Line: 1, Column: 1}
	if len(src) > REPLInputLimit || strings.ContainsAny(src, "\r\n") {
		return &token.Diagnostic{At: origin, Message: "REPL expects one line of at most 64 KiB"}
	}
	stmt, spec, err := parser.ParseREPLLine(replFile, src)
	if err != nil {
		if d, ok := err.(*token.Diagnostic); ok {
			d.SourceLine = diagnosticLine(src, d.At.Line)
		}
		return err
	}
	if stmt == nil && spec == nil {
		return nil
	}
	locals := r.frame.scopes[0]
	m := machine{root: r.root, out: r.out}
	defer func() {
		if v := recover(); v != nil {
			switch d := v.(type) {
			case *token.Diagnostic:
				d.SourceLine = diagnosticLine(src, d.At.Line)
				err = d
			default:
				panic(v)
			}
		}
		if !replStateFits(locals, r.frame.fn.imports) {
			r.closed = true
			r.frame = frame{} // release the exhausted session; never replay it
			err = ErrREPLStateLimit
		}
	}()
	if spec != nil {
		a := spec.Alias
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
			m.fail(a.At, "the REPL only imports standard-library packages; got %q", spec.Path)
		}
		return nil
	}

	if stmt.Kind == "let" || stmt.Kind == "assign" {
		name := stmt.Names[0]
		if name.Text != "_" {
			_, declared := locals[name.Text]
			if stmt.Kind == "let" {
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
		visible[name] = origin
	}
	fn := *r.frame.fn
	fn.decl.Body = []ast.Stmt{*stmt}
	check := machine{check: &checkState{}}
	check.validateBindingsIn(&fn, visible)
	if len(check.check.diagnostics) != 0 {
		d := check.check.diagnostics[0]
		d.SourceLine = diagnosticLine(src, d.At.Line)
		return d
	}
	if stmt.Kind != "expr" {
		// The block owns a new scope slot but uses the same session map.
		m.block(&r.frame, []ast.Stmt{*stmt}, locals)
		return nil
	}
	m.step(stmt.At)
	value := m.eval(&r.frame, stmt.Value)
	// Print/Println already emitted output. A null obtained by a pure
	// expression (including a library call) is still a displayable value.
	if value == nil && m.written > 0 {
		return nil
	}
	m.writeREPLPreview(stmt.At, value, interactive)
	return nil
}

// Walk only live values, tracking identity for shared/cyclic collections.
// Meter collection capacity and value slots before putting them on the stack.
func replStateFits(locals map[string]any, imports map[string]*module) bool {
	budget := replStateLimit
	for name := range imports {
		budget -= 1024 + len(name)
	}
	pending := make([]any, 0, len(locals))
	for name, v := range locals {
		budget -= 32 + len(name)
		pending = append(pending, v)
	}
	lists, dicts := make(map[*list]bool), make(map[*ordered]bool)
	tuples := make(map[*tupleValue]bool)
	for len(pending) > 0 && budget >= 0 {
		i := len(pending) - 1
		v := pending[i]
		pending[i] = nil
		pending = pending[:i]
		switch v := v.(type) {
		case string:
			budget -= 16 + len(v)
		case *regexPattern:
			budget -= 256 + v.sourceBytes + 64*v.work
		case *randomGenerator:
			budget -= 16
		case *globPattern:
			budget -= 256 + v.sourceBytes + 64*v.work
		case *textReplacer:
			budget -= 2100 + 40*len(v.rules) + v.ruleBytes
		case textLines:
			budget -= 16 + len(v.path)
		case textTryLines:
			budget -= 64 + len(v.path)
		case inputResult:
			budget -= 32
			if v.failure != nil {
				budget -= len(v.failure.code) + len(v.failure.message)
			} else {
				pending = append(pending, v.value)
			}
		case *list:
			if !lists[v] {
				lists[v] = true
				budget -= 32 + 24*cap(v.items)
				if budget >= 0 {
					pending = append(pending, v.items...)
				}
			}
		case *tupleValue:
			if !tuples[v] {
				tuples[v] = true
				budget -= 32 + 24*len(v.items)
				if budget >= 0 {
					pending = append(pending, v.items...)
				}
			}
		case *ordered:
			if !dicts[v] {
				dicts[v] = true
				budget -= 64 + 64*len(v.keys) + 16*cap(v.keys)
				if budget >= 0 {
					for _, k := range v.keys {
						pending = append(pending, k, v.items[k])
					}
				}
			}
		}
	}
	return budget >= 0
}
