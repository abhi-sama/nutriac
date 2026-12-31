package compiler

import (
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// Definition is the declaration and the exact source used to find it.
type Definition struct {
	File   string
	Range  token.Span
	Source string
}

type definitionQuery struct {
	file       string
	at         token.Point
	target     token.Pos
	name       string
	function   *function
	native     *editorNativeDoc
	useRange   token.Span
	completion *completionQuery
}

// FindDefinition resolves a source position against the entry package and
// its current local imports. file is the canonical absolute source name, and
// at uses the parser's one-based rune coordinates. Nothing is executed.
func FindDefinition(entry string, overlay map[string]string, file string, at token.Point) *Definition {
	query, sources := resolveDefinition(entry, overlay, file, at)
	if query != nil {
		if src, ok := sources[query.target.File]; ok && query.name != "" {
			return &Definition{query.target.File, token.WordSpan(query.target, query.name), src}
		}
	}
	return nil
}

// FunctionHover describes a resolved Nutria function and the origin token to
// which the signature applies. Dynamic members have no signature.
type FunctionHover struct {
	Signature     string
	Range         token.Span
	Documentation string
	Native        bool
}

// FindFunctionHover uses the same current-source resolution as FindDefinition.
func FindFunctionHover(entry string, overlay map[string]string, file string, at token.Point) *FunctionHover {
	query, _ := resolveDefinition(entry, overlay, file, at)
	if query == nil {
		return nil
	}
	if query.native != nil {
		return &FunctionHover{Signature: query.native.signature, Range: query.useRange, Documentation: query.native.documentation, Native: true}
	}
	if query.function == nil {
		return nil
	}
	signature := functionSignature(query.function)
	if signature == "" {
		return nil
	}
	return &FunctionHover{Signature: signature, Range: query.useRange}
}

func functionSignature(resolved *function) string {
	fn := &resolved.decl
	var signature strings.Builder
	signature.WriteString("fun ")
	if fn.Receiver.Text != "" {
		signature.WriteString(fn.Receiver.Text)
		signature.WriteString("::")
	}
	signature.WriteString(fn.Name.Text)
	signature.WriteByte('(')
	contract := 0
	for i, p := range fn.Params {
		if i > 0 {
			signature.WriteString(", ")
		}
		signature.WriteString(p.Text)
		if contract < len(fn.Contracts) && fn.Contracts[contract].Index == i {
			kind := fn.Contracts[contract].Type.Text
			if ambiguousContractAlias(resolved.ambiguousImports, kind) || !knownContract(kind) && !isTimestampContract(resolved.imports, kind) && enumContract(resolved.pkg, resolved.imports, kind) == nil && recordContract(resolved.pkg, resolved.imports, kind) == nil {
				return ""
			}
			signature.WriteString(": ")
			signature.WriteString(kind)
			contract++
		}
	}
	signature.WriteByte(')')
	if fn.Return != nil {
		kind := fn.Return.Type.Text
		if ambiguousContractAlias(resolved.ambiguousImports, kind) || !knownReturnContract(kind) && resolved.returnEnum == nil && resolved.returnRecord == nil && !resolved.returnTimestamp {
			return ""
		}
		signature.WriteByte(' ')
		signature.WriteString(kind)
	}
	return signature.String()
}

func resolveDefinition(entry string, overlay map[string]string, file string, at token.Point) (*definitionQuery, map[string]string) {
	if !filepath.IsAbs(file) || at.Line < 1 || at.Column < 1 {
		return nil, nil
	}
	query := &definitionQuery{file: file, at: at}
	sources := runSymbolQuery(entry, newCheckState(overlay), query)
	if sources == nil {
		return nil, nil
	}
	return query, sources
}

func runSymbolQuery(entry string, state *checkState, query *definitionQuery) map[string]string {

	state.definition = query
	m := machine{check: state}
	m.tryCheck(func() { m.prepare(entry, io.Discard, true) })
	if state.halted {
		return nil
	}
	return m.sources
}

func (q *definitionQuery) link(use token.Pos, name string, declaration token.Pos, fn *function) {
	if declaration.File == "" || use.File != q.file || int32(use.Line) != q.at.Line {
		return
	}
	word := token.WordSpan(use, name)
	if q.at.Column >= word[1] && q.at.Column < word[3] {
		q.target, q.name, q.function, q.useRange = declaration, name, fn, word
	}
}

// Link the selected record name (not the package qualifier) in annotations.
func (m *machine) linkRecordContractUse(use token.Token, record *recordType, ambiguousImports map[string]bool) {
	if record == nil || m.check == nil || m.check.definition == nil || record.pkg.partial || record.pkg.ambiguous[record.name.Text] || ambiguousContractAlias(ambiguousImports, use.Text) {
		return
	}
	at := use.At
	member := record.name.Text
	if strings.Contains(use.Text, ".") {
		at.Column = int(use.End.Column) - utf8.RuneCountInString(member)
	}
	m.check.definition.link(at, member, record.name.At, nil)
}

// Record member queries use only a receiver proven by the existing checker.
// Unknown or ambiguous types do not offer speculative suggestions.
func (q *definitionQuery) recordMember(e *ast.Expr, kind *recordType, caller *module) {
	if kind == nil || kind.pkg.partial || kind.pkg.ambiguous[kind.name.Text] || e.At.File != q.file || int32(e.At.Line) != q.at.Line {
		return
	}
	if q.completion != nil {
		if e.Text != completionMarker || e.At.Point() != q.at {
			return
		}
		c := q.completion
		for _, field := range kind.fields {
			name := field.Name.Text
			if !kind.pkg.ambiguous[kind.name.Text+"."+name] && strings.HasPrefix(name, c.prefix) {
				c.items = append(c.items, Completion{Name: name, Signature: field.Contract.Text, Kind: CompletionField})
			}
		}
		for name, method := range kind.methods {
			if (kind.pkg != caller && !exported(name)) || kind.pkg.ambiguous[kind.name.Text+"."+name] || !strings.HasPrefix(name, c.prefix) {
				continue
			}
			if signature := functionSignature(method); signature != "" && len(method.paramSlots) == namedParamCount(method) {
				c.items = append(c.items, Completion{Name: name, Signature: signature, Function: true, HasArguments: len(method.decl.Params) > 1, Kind: CompletionMethod})
			}
		}
		return
	}
	if kind.pkg.ambiguous[kind.name.Text+"."+e.Text] {
		return
	}
	if slot, ok := kind.slots[e.Text]; ok {
		q.link(e.At, e.Text, kind.fields[slot].Name.At, nil)
	} else if method := kind.methods[e.Text]; method != nil && (kind.pkg == caller || exported(e.Text)) {
		q.link(e.At, e.Text, method.decl.Name.At, method)
	}
}

// Completion at a recoverable record constructor key (the colon is present)
// only offers fields not explicitly supplied elsewhere in that constructor.
func (q *definitionQuery) completeRecordFields(kind *recordType, fields []*ast.Expr) {
	for _, field := range fields {
		if field.Text != completionMarker || field.At.File != q.file || field.At.Point() != q.at {
			continue
		}
		used := make(map[string]bool, len(fields))
		for _, f := range fields {
			used[f.Text] = true
		}
		c := q.completion
		for _, f := range kind.fields {
			name := f.Name.Text
			if !used[name] && !kind.pkg.ambiguous[kind.name.Text+"."+name] && strings.HasPrefix(name, c.prefix) {
				c.items = append(c.items, Completion{Name: name, Signature: f.Contract.Text, Kind: CompletionField})
			}
		}
		return
	}
}

func recordEditorMemberKnown(kind *recordType, name string) bool {
	return kind != nil && !kind.pkg.partial && !kind.pkg.ambiguous[kind.name.Text] && !kind.pkg.ambiguous[kind.name.Text+"."+name]
}

// Duplicate import aliases are errors; their first declaration must not
// become a spurious receiver proof in an editor query.
func ambiguousContractAlias(ambiguous map[string]bool, name string) bool {
	alias, _, qualified := strings.Cut(name, ".")
	return qualified && ambiguous[alias]
}
