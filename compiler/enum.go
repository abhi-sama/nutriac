package compiler

import (
	"fmt"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// Both the declaration and each of its variants have run-local identity.
// Variants are interned once, not allocated or boxed afresh at each use.
type enumType struct {
	pkg      *module
	name     token.Token
	order    []token.Token
	variants map[string]*enumValue
}

type enumValue struct {
	kind *enumType
	name token.Token
}

func (t *enumType) label() string { return t.pkg.name + "." + t.name.Text }

func (m *machine) registerEnums(pkg *module, decls []ast.Enum) {
	for _, decl := range decls {
		name := decl.Name.Text
		if name == "_" || knownReturnContract(name) || pkg.enums[name] != nil {
			if m.check != nil && pkg.enums[name] != nil {
				if pkg.ambiguous == nil {
					pkg.ambiguous = make(map[string]bool)
				}
				pkg.ambiguous[name] = true
			}
			m.enumError(decl.Name.At, decl.Name.Span(), "invalid or duplicate enum %s", name)
			continue
		}
		kind := &enumType{pkg: pkg, name: decl.Name, order: decl.Variants, variants: make(map[string]*enumValue, len(decl.Variants))}
		values := make([]enumValue, len(decl.Variants))
		for i, v := range decl.Variants {
			if v.Text == "_" || kind.variants[v.Text] != nil {
				if m.check != nil {
					if pkg.ambiguous == nil {
						pkg.ambiguous = make(map[string]bool)
					}
					pkg.ambiguous[name] = true
				}
				m.enumError(v.At, v.Span(), "invalid or duplicate variant %s.%s", name, v.Text)
				continue
			}
			values[i] = enumValue{kind: kind, name: v}
			kind.variants[v.Text] = &values[i]
		}
		if pkg.enums == nil {
			pkg.enums = make(map[string]*enumType)
		}
		pkg.enums[name] = kind
		m.hasEnums = true
	}
}

func (m *machine) enumError(at token.Pos, span token.Span, format string, args ...any) {
	m.report(&token.Diagnostic{At: at, Range: span, Code: token.InvalidEnum, Message: fmt.Sprintf(format, args...)})
}

func enumContract(pkg *module, imports map[string]*module, name string) *enumType {
	if alias, member, qualified := strings.Cut(name, "."); qualified {
		mod := imports[alias]
		if mod != nil && exported(member) {
			return mod.enums[member]
		}
		return nil
	}
	return pkg.enums[name]
}

// A declaration's name isn't itself a value. Resolve only the whole member
// expression, without evaluating a package or making its enum a runtime value.
func (m *machine) resolveEnumVariant(fn *function, e *ast.Expr, visible map[string]token.Pos, query *definitionQuery, required bool) (*enumValue, bool) {
	base := e.Args[0]
	var kind *enumType
	switch base.Kind {
	case "identifier":
		if _, local := visible[base.Text]; !local && fn.imports[base.Text] == nil {
			kind = fn.pkg.enums[base.Text]
		}
	case "member":
		alias := base.Args[0]
		if alias.Kind == "identifier" {
			if _, local := visible[alias.Text]; !local {
				if mod := fn.imports[alias.Text]; mod != nil {
					kind = mod.enums[base.Text]
					if kind != nil && !exported(base.Text) {
						m.enumError(base.At, token.WordSpan(base.At, base.Text), "enum %s.%s is not exported", alias.Text, base.Text)
						return nil, true
					}
					if mod.partial && required {
						return nil, true
					}
				}
			}
		}
	}
	if kind == nil {
		if required {
			m.enumError(base.At, token.WordSpan(base.At, base.Text), "unknown enum in case; expected a qualified variant")
		}
		return nil, required
	}
	if query != nil {
		if kind.pkg.partial || kind.pkg.ambiguous[kind.name.Text] || base.Kind == "member" && fn.ambiguousImports[base.Args[0].Text] {
			return nil, true
		}
		query.link(base.At, base.Text, kind.name.At, nil)
		if query.completion != nil && e.Text == completionMarker && e.At.File == query.file && e.At.Point() == query.at {
			c := query.completion
			for name := range kind.variants {
				if strings.HasPrefix(name, c.prefix) {
					c.items = append(c.items, Completion{Name: name, Signature: kind.name.Text, Kind: CompletionEnumMember})
				}
			}
			return nil, true
		}
	}
	value := kind.variants[e.Text]
	if value == nil {
		m.enumError(e.At, token.WordSpan(e.At, e.Text), "%s has no variant %s", kind.name.Text, e.Text)
	} else {
		if query != nil {
			query.link(e.At, e.Text, value.name.At, nil)
		}
		if m.check == nil {
			if m.enumValues == nil {
				m.enumValues = make(map[*ast.Expr]*enumValue)
			}
			m.enumValues[e] = value
			e.Kind = "enumVariant" // lower resolved constants without taxing ordinary member access
		}
	}
	return value, true
}

func enumParameterProofs(fn *function) map[string]*enumType {
	var out map[string]*enumType
	for _, c := range fn.contracts {
		name := fn.decl.Params[c.slot].Text
		if c.enum != nil && name != "_" {
			if out == nil {
				out = make(map[string]*enumType)
			}
			out[name] = c.enum
		}
	}
	return out
}
