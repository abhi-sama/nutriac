package parser

import (
	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/token"
)

// ParseREPLLine shares the language grammar and keeps positions relative to
// the input line. It intentionally accepts only a single simple operation.
func ParseREPLLine(file, src string) (stmt *ast.Stmt, spec *ast.Import, err error) {
	return ParseREPLLineWithImports(file, src, nil)
}

// ParseREPLLineWithImports recognizes syntax tied to active standard imports.
func ParseREPLLineWithImports(file, src string, imports []ast.Import) (stmt *ast.Stmt, spec *ast.Import, err error) {
	ts, err := lexer.Scan(file, src)
	if err != nil {
		return nil, nil, err
	}
	p := parser{ts: ts, repl: true}
	if typedJSONSyntax {
		p.typedJSONImports(imports)
	}
	defer func() {
		if v := recover(); v != nil {
			d, ok := v.(*token.Diagnostic)
			if !ok {
				panic(v)
			}
			stmt, spec, err = nil, nil, d
		}
	}()
	p.sep()
	start := p.cur()
	switch start.Kind {
	case token.EOF:
		return nil, nil, nil
	case "import":
		p.read()
		if p.at("(") {
			p.unexpected(p.cur(), "the REPL accepts one import at a time")
		}
		i := p.importSpec()
		spec = &i
	case "fun", "pkg", "if", "match", "for", "ret", "return", "break", "continue":
		p.unexpected(start, "the REPL accepts expressions, let, assignments, and single standard-library imports")
	default:
		s := p.statement()
		stmt = &s
	}
	p.sep()
	if !p.at(token.EOF) {
		p.unexpected(p.cur(), "the REPL accepts one operation per line")
	}
	return stmt, spec, nil
}

// REPLSubmission holds at most one operation from an interactive prompt.
type REPLSubmission struct {
	Stmt     *ast.Stmt
	Import   *ast.Import
	Function *ast.Function
	Record   *ast.Record
	Enum     *ast.Enum
}

// ParseREPLSubmission parses one terminal operation. An incomplete submission
// also returns its diagnostic, for use if the input stream ends before it is
// completed. Ordinary string literals cannot cross physical line boundaries.
func ParseREPLSubmission(file, src string) (submission REPLSubmission, incomplete bool, err error) {
	return ParseREPLSubmissionWithImports(file, src, nil)
}

// ParseREPLSubmissionWithImports also recognizes existing import aliases.
func ParseREPLSubmissionWithImports(file, src string, imports []ast.Import) (submission REPLSubmission, incomplete bool, err error) {
	// Enter adds a physical line break. A grammar position that rejects that
	// break cannot become valid just by appending another physical line.
	ts, lexIncomplete, lexErr := lexer.ScanInteractive(file, src+"\n")
	if lexErr != nil && !lexIncomplete {
		return REPLSubmission{}, false, lexErr
	}
	p := parser{ts: ts, repl: true}
	if typedJSONSyntax {
		p.typedJSONImports(imports)
	}
	defer func() {
		if v := recover(); v != nil {
			d, ok := v.(*token.Diagnostic)
			if !ok {
				panic(v)
			}
			submission, incomplete, err = REPLSubmission{}, p.incomplete, d
			if incomplete && lexIncomplete {
				err = lexErr
			}
		}
	}()
	p.sep()
	start := p.cur()
	switch start.Kind {
	case token.EOF:
	case "import":
		p.read()
		if p.at("(") {
			p.unexpected(p.cur(), "the REPL accepts one import at a time")
		}
		i := p.importSpec()
		submission.Import = &i
	case "fun":
		p.read()
		// A named definition has an ordinary function body, not prompt grammar.
		p.repl = false
		f := p.namedFunctionDecl()
		submission.Function = &f
	case "pkg", "if", "match", "for", "ret", "return", "break", "continue":
		p.unexpected(start, "the REPL accepts expressions, let, assignments, named functions, records, enums, methods, and single standard-library imports")
	default:
		switch {
		case start.Kind == token.Identifier && p.peek("::"):
			p.repl = false
			method := p.methodDecl()
			submission.Function = &method
		// Contextual declaration words still work as ordinary identifiers.
		case isRecordIntroducer(start) && p.peek(token.Identifier):
			p.read()
			rec := p.recordDecl()
			submission.Record = &rec
		case start.Kind == token.Identifier && p.peek(token.Identifier) && start.Text == "enum":
			p.read()
			enum := p.enumDecl()
			submission.Enum = &enum
		default:
			stmt := p.statement()
			submission.Stmt = &stmt
		}
	}
	p.sep()
	if !p.at(token.EOF) {
		p.unexpected(p.cur(), "the REPL accepts one operation per submission")
	}
	if lexIncomplete {
		return REPLSubmission{}, true, lexErr
	}
	return submission, false, nil
}
