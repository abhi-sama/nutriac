package compiler

import (
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/token"
)

const (
	completionMarker = "_nutria_completion"
	completionLimit  = 100
)

// CompletionKind describes the declaration for editor-specific icons.
type CompletionKind uint8

const (
	CompletionDefault CompletionKind = iota
	CompletionField
	CompletionMethod
	CompletionEnumMember
	CompletionRecord
	CompletionEnum
)

// Completion describes a visible value or callable declaration. Callers use
// Function, HasArguments, and the original site's HasParen to build an edit.
type Completion struct {
	Name          string
	Signature     string
	Documentation string
	Function      bool
	HasArguments  bool
	Kind          CompletionKind
}

type Completions struct {
	Items      []Completion
	Range      token.Span
	HasParen   bool
	Incomplete bool
}

type completionQuery struct {
	prefix string
	items  []Completion
	seen   bool
}

// Complete returns suggestions for an expression at a position in an open
// Nutria source snapshot. Only a temporary copy is parsed, never executed.
func Complete(entry string, overlay map[string]string, file string, at token.Point) Completions {
	if !filepath.IsAbs(file) || at.Line < 1 || at.Column < 1 {
		return Completions{}
	}
	src, ok := overlay[file]
	if !ok || len(src) > sourceLimit {
		return Completions{}
	}
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	ts, pieces, err := lexer.ScanLayout(file, src)
	if err != nil || inCompletionComment(pieces, at) {
		return Completions{}
	}
	start, end := at, at
	for _, t := range ts {
		a, b := t.At.Point(), t.End
		if a.Line != at.Line {
			continue
		}
		if t.Kind == token.Identifier && a.Column <= at.Column && at.Column <= b.Column {
			start, end = a, b
			break
		}
		// Do not replace part of a literal, a keyword, or a multi-rune operator.
		if a.Column < at.Column && at.Column < b.Column ||
			(at.Column == b.Column && (t.Kind == token.String || t.Kind == token.Integer || t.Kind == token.Float)) {
			return Completions{}
		}
	}
	hasParen := false
	for _, t := range ts {
		if t.At.Line == int(end.Line) && t.At.Column >= int(end.Column) {
			hasParen = t.Kind == "("
			break
		}
	}
	lineStart, ok := completionLineStart(src, at.Line)
	if !ok {
		return Completions{}
	}
	line, _, _ := strings.Cut(src[lineStart:], "\n")
	begin := runeByteIndex(line, start.Column-1)
	cursor := runeByteIndex(line, at.Column-1)
	finish := runeByteIndex(line, end.Column-1)
	if begin < 0 || cursor < 0 || finish < 0 {
		return Completions{}
	}
	state := newCheckState(overlay)
	state.overlay[file] = src[:lineStart+begin] + completionMarker + src[lineStart+finish:]
	q := &completionQuery{prefix: line[begin:cursor]}
	query := &definitionQuery{file: file, at: start, completion: q}
	if runSymbolQuery(entry, state, query) == nil {
		return Completions{}
	}
	sort.Slice(q.items, func(i, j int) bool {
		a, b := q.items[i], q.items[j]
		if a.Function != b.Function {
			return !a.Function
		}
		return a.Name < b.Name
	})
	out := Completions{
		Items: q.items, Range: token.Span{start.Line, start.Column, end.Line, end.Column},
		HasParen: hasParen, Incomplete: len(q.items) > completionLimit,
	}
	if out.Incomplete {
		out.Items = out.Items[:completionLimit]
	}
	return out
}

func completionLineStart(src string, line int32) (int, bool) {
	i := 0
	for l := int32(1); l < line; l++ {
		j := strings.IndexByte(src[i:], '\n')
		if j < 0 {
			return 0, false
		}
		i += j + 1
	}
	if i == 0 && strings.HasPrefix(src, "\ufeff") {
		i = len("\ufeff")
	}
	return i, true
}

func runeByteIndex(line string, col int32) int {
	i := 0
	for ; col > 0 && i < len(line); col-- {
		_, n := utf8.DecodeRuneInString(line[i:])
		i += n
	}
	if col != 0 {
		return -1
	}
	return i
}

func inCompletionComment(pieces []lexer.Lexeme, at token.Point) bool {
	for _, p := range pieces {
		if p.Kind != lexer.Comment || p.At.Line > at.Line || (p.At.Line == at.Line && p.At.Column > at.Column) {
			continue
		}
		lastNL := strings.LastIndexByte(p.Raw, '\n')
		line, column := p.At.Line, p.At.Column
		if lastNL >= 0 {
			line += int32(strings.Count(p.Raw, "\n"))
			column = 1
		}
		column += int32(utf8.RuneCountInString(p.Raw[lastNL+1:]))
		if at.Line < line || at.Line == line && at.Column <= column {
			return true
		}
	}
	return false
}

func (q *completionQuery) capture(e *ast.Expr, fn *function, visible map[string]token.Pos, ambiguous map[string]int) {
	if q.seen {
		return
	}
	q.seen = true
	addFunctions := func(pkg *module, exportedOnly bool) {
		for name, candidate := range pkg.funcs {
			if pkg.ambiguous[name] || !strings.HasPrefix(name, q.prefix) {
				continue
			}
			if exportedOnly {
				if !exported(name) {
					continue
				}
			} else {
				_, shadowed := visible[name]
				_, imported := fn.imports[name]
				if shadowed || imported {
					continue
				}
			}
			signature := functionSignature(candidate)
			if signature != "" && len(candidate.paramSlots) == namedParamCount(candidate) {
				q.items = append(q.items, Completion{Name: name, Signature: signature, Function: true, HasArguments: len(candidate.decl.Params) > 0})
			}
		}
	}
	switch e.Kind {
	case "member":
		if len(e.Args) == 0 || e.Args[0].Kind != "identifier" {
			return
		}
		alias := e.Args[0].Text
		if _, shadowed := visible[alias]; shadowed || fn.ambiguousImports[alias] {
			return
		}
		if imported := fn.imports[alias]; imported != nil && !imported.partial {
			addFunctions(imported, true)
			q.addTypes(imported, true, visible, fn)
			// Use the actual runtime exports, including any build-tag gating.
			// Descriptors supply signatures and arity without source declarations.
			for name := range imported.native {
				if exported(name) && !imported.ambiguous[name] && imported.funcs[name] == nil && strings.HasPrefix(name, q.prefix) {
					q.items = append(q.items, nativeCompletion(imported, alias, name))
				}
			}
		}
	case "identifier":
		for name := range visible {
			if ambiguous[name] == 0 && strings.HasPrefix(name, q.prefix) {
				q.items = append(q.items, Completion{Name: name})
			}
		}
		addFunctions(fn.pkg, false)
		q.addTypes(fn.pkg, false, visible, fn)
		if !fn.pkg.partial {
			for name := range core {
				_, shadowed := visible[name]
				if !shadowed && fn.imports[name] == nil && !fn.ambiguousImports[name] &&
					fn.pkg.funcs[name] == nil && !fn.pkg.ambiguous[name] && strings.HasPrefix(name, q.prefix) {
					q.items = append(q.items, nativeCompletion(nil, "", name))
				}
			}
		}
	}
}

func namedParamCount(fn *function) int {
	n := 0
	for _, p := range fn.decl.Params {
		if p.Text != "_" {
			n++
		}
	}
	return n
}

// Declared types are useful as a prefix for record construction and enum
// qualification, but are not themselves runtime values.
func (q *completionQuery) addTypes(pkg *module, exportedOnly bool, visible map[string]token.Pos, fn *function) {
	add := func(name string, kind CompletionKind) {
		if pkg.partial || pkg.ambiguous[name] || !strings.HasPrefix(name, q.prefix) {
			return
		}
		if exportedOnly {
			if !exported(name) {
				return
			}
		} else if _, local := visible[name]; local || fn.imports[name] != nil {
			return
		}
		q.items = append(q.items, Completion{Name: name, Kind: kind})
	}
	for name := range pkg.records {
		add(name, CompletionRecord)
	}
	for name := range pkg.enums {
		add(name, CompletionEnum)
	}
}
