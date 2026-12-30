package compiler

import (
	"fmt"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// A shallow, proven value kind. An empty value carries no information; this
// analysis never checks unannotated callees or executes an expression.
type nominalProof struct {
	record *recordType
	enum   *enumType
	other  string
}

func proofFromContract(record *recordType, enum *enumType, name string, timestamp bool) nominalProof {
	if timestamp {
		return nominalProof{other: timestampContractLabel}
	}
	if record != nil || enum != nil {
		return nominalProof{record: record, enum: enum}
	}
	if knownReturnContract(name) {
		return nominalProof{other: name}
	}
	if typedJSONEnabled {
		return nominalProof{other: typedJSONOuterProof(name)}
	}
	return nominalProof{}
}

func (p nominalProof) mismatch(got nominalProof) bool {
	// All supported contract kinds describe exact outer kinds. An
	// unknown value or absent contract cannot establish a mismatch.
	return p != (nominalProof{}) && got != (nominalProof{}) && p != got
}

func (p nominalProof) label() string {
	switch {
	case p.record != nil:
		return p.record.updateLabel()
	case p.enum != nil:
		return p.enum.label()
	default:
		return p.other
	}
}

// Only direct calls to the standard module supply these facts. Nothing here
// parses data or infers the payload of a Result.
func datetimeCallProof(e *ast.Expr, fn *function, visible map[string]token.Pos) nominalProof {
	callee := e.Args[0]
	if callee.Kind != "member" || callee.Args[0].Kind != "identifier" {
		return nominalProof{}
	}
	alias := callee.Args[0].Text
	if _, local := visible[alias]; local || fn.ambiguousImports[alias] {
		return nominalProof{}
	}
	if mod := fn.imports[alias]; mod == nil || !mod.datetime {
		return nominalProof{}
	}
	switch callee.Text {
	case "Parse", "Now":
		return nominalProof{other: timestampContractLabel}
	default:
		return nominalProof{}
	}
}

type nominalNode struct {
	expr   *ast.Expr
	proof  nominalProof // validated literal kind, if there is one
	target *function    // direct target already resolved for arity checking
	rule   string       // resolved native argument rule, if available
}

// Bindings already validate expressions in parent-before-child order. Visit
// just the nodes that need proof facts in reverse, so long member/call chains
// take linear work without adding recursion or taxing normal execution.
func (m *machine) checkNominalExpr(root *ast.Expr, nodes []nominalNode, fn *function, local func(string) nominalProof) nominalProof {
	if len(nodes) == 0 {
		if root.Kind == "identifier" {
			return local(root.Text)
		}
		return nominalProof{other: knownNonRecordLiteral(root)}
	}
	inferred := make(map[*ast.Expr]nominalProof)
	proof := func(e *ast.Expr) nominalProof {
		if e.Kind == "identifier" {
			return local(e.Text)
		}
		if p, ok := inferred[e]; ok {
			return p
		}
		return nominalProof{other: knownNonRecordLiteral(e)}
	}
	query := m.check.definition
	for i := len(nodes) - 1; i >= 0 && (query != nil || !m.diagnosticLimitReached()); i-- {
		e, p := nodes[i].expr, nodes[i].proof
		switch e.Kind {
		case "record":
			if r := p.record; r != nil && (r.fieldRecords != nil || r.fieldEnums != nil || r.fieldTimestamps != nil || typedJSONEnabled && typedJSONRichRecord(r)) {
				_, fields := recordLiteralParts(e)
				for _, field := range fields {
					slot := r.slots[field.Text] // literal shape was already validated
					want := nominalProof{record: r.fieldRecords[slot], enum: r.fieldEnums[slot]}
					if typedJSONEnabled && typedJSONRichRecord(r) && want == (nominalProof{}) {
						want.other = typedJSONOuterProof(r.fields[slot].Contract.Text)
					}
					if r.fieldTimestamps[slot] {
						want.other = timestampContractLabel
					}
					got := proof(field.Args[0])
					mismatch := want.mismatch(got)
					if typedJSONEnabled {
						if handled, bad := r.typedFieldProofMismatch(slot, got); handled {
							mismatch = bad
						}
					}
					if mismatch {
						m.report(&token.Diagnostic{At: field.At, Range: field.Range, Code: token.ContractMismatch,
							Message: fmt.Sprintf("%s.%s expects %s, got %s", r.name.Text, field.Text, r.fields[slot].Contract.Text, got.label())})
					} else if typedJSONEnabled {
						m.checkTypedJSONRecordFieldLiteral(r, slot, field.Args[0], proof)
					}
					if m.diagnosticLimitReached() {
						break
					}
				}
			}
		case "membership", "range", "halfOpenRange":
			p.other = m.checkMembership(e, proof)
		case "unary", "binary", "index":
			if (e.Text == "==" || e.Text == "!=") && (proof(e.Args[0]).other == "Result" || proof(e.Args[1]).other == "Result") {
				m.report(resultComparison(e.At, e.Text))
			}
			p = returnExpressionProof(e, proof)
		case "member":
			if p.enum == nil {
				kind := proof(e.Args[0]).record
				if query != nil {
					query.recordMember(e, kind, fn.pkg)
					if !recordEditorMemberKnown(kind, e.Text) {
						continue
					}
				}
				p = m.checkRecordMember(e, kind)
			}
		case "call":
			if typedJSONEnabled {
				m.checkTypedJSONCallOperands(e, fn, nodes[i].proof, proof)
			}
			callee := e.Args[0]
			target := nodes[i].target
			offset := 0
			if target == nil && callee.Kind == "member" {
				if r := proof(callee.Args[0]).record; r != nil && (r.pkg == fn.pkg || exported(callee.Text)) && (query == nil || recordEditorMemberKnown(r, callee.Text)) {
					target = r.methods[callee.Text]
					offset = 1 // the declared self parameter is already the receiver
				}
			}
			if target != nil && offset != 0 && len(target.decl.Params) != len(e.Args) {
				m.report(wrongArgumentCount(e.At, target.decl.Name.Text, len(target.decl.Params)-offset, len(e.Args)-1))
			}
			if nodes[i].rule != "" {
				m.checkNativeArguments(e, fn, nodes[i].rule, proof)
			}
			if target != nil && len(target.decl.Params) == len(e.Args)-1+offset {
				for _, c := range target.contracts {
					want := proofFromContract(c.record, c.enum, c.kind, c.timestamp)
					if c.slot < offset || want == (nominalProof{}) && !(typedJSONEnabled && c.typedShapeKnown()) {
						continue
					}
					arg := e.Args[1+c.slot-offset]
					got := proof(arg)
					mismatch := want.mismatch(got)
					if typedJSONEnabled {
						if handled, bad := c.typedProofMismatch(got); handled {
							mismatch = bad
						}
					}
					if mismatch {
						m.report(&token.Diagnostic{At: e.At, Range: arg.Range, Code: token.ContractMismatch,
							Message: fmt.Sprintf("%s: parameter %s expects %s, got %s", target.decl.Name.Text, target.decl.Params[c.slot].Text, c.kind, got.label())})
					}
					if m.diagnosticLimitReached() {
						break
					}
				}
				if target.decl.Return != nil && (query == nil || !ambiguousContractAlias(target.ambiguousImports, target.decl.Return.Type.Text)) {
					p = proofFromContract(target.returnRecord, target.returnEnum, target.decl.Return.Type.Text, target.returnTimestamp)
				}
			}
		}
		// No parent will query the root, so avoid storing it.
		if e == root {
			return p
		}
		if p != (nominalProof{}) {
			inferred[e] = p
		}
	}
	return proof(root)
}
