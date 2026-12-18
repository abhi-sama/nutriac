package compiler

import (
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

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
// which the signature applies. Builtins and dynamic members have no signature.
type FunctionHover struct {
	Signature string
	Range     token.Span
}

// FindFunctionHover uses the same current-source resolution as FindDefinition.
func FindFunctionHover(entry string, overlay map[string]string, file string, at token.Point) *FunctionHover {
	query, _ := resolveDefinition(entry, overlay, file, at)
	if query == nil || query.function == nil {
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
			if !knownContract(kind) && enumContract(resolved.pkg, resolved.imports, kind) == nil && recordContract(resolved.pkg, resolved.imports, kind) == nil {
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
		if !knownReturnContract(kind) && resolved.returnEnum == nil && resolved.returnRecord == nil {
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
func (m *machine) linkRecordContractUse(use token.Token, record *recordType) {
	if record == nil || m.check == nil || m.check.definition == nil {
		return
	}
	at := use.At
	member := record.name.Text
	if strings.Contains(use.Text, ".") {
		at.Column = int(use.End.Column) - utf8.RuneCountInString(member)
	}
	m.check.definition.link(at, member, record.name.At, nil)
}
