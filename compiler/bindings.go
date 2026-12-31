package compiler

import (
	"fmt"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// Validate lexical names after registration of all functions and imports, but
// before any entry code runs. Ordinary execution checks bindings; explicit
// preflight also checks provable argument kinds, without evaluating code.
func (m *machine) validateBindings(fn *function) {
	m.validateBindingsIn(fn, nil)
}

func (m *machine) validateBindingsIn(fn *function, visible map[string]token.Pos) {
	var query *definitionQuery
	if m.check != nil {
		query = m.check.definition
	}
	if query != nil && (fn.decl.Name.At.File != query.file || int32(fn.decl.Name.At.Line) > query.at.Line) {
		return
	}
	if visible == nil {
		visible = make(map[string]token.Pos)
	}
	var ambiguous map[string]int
	if query != nil {
		ambiguous = make(map[string]int)
	}
	for _, param := range fn.decl.Params {
		if param.Text != "_" {
			collision := m.rejectImportShadow(fn, param, visible, fn.decl.Params)
			if _, duplicate := visible[param.Text]; query != nil && (duplicate || collision) {
				ambiguous[param.Text]++
			}
			visible[param.Text] = param.At
		}
	}
	type captureScope struct {
		plan *closurePlan
		seen map[string]bool
	}
	var scopes []captureScope
	compactEligible := m.check == nil
	liveLocals, peakLocals := 0, 0
	// A zero owner is an ordinary function local. Positive owners are
	// lexical closure depths, independent of runtime invocation.
	var owners map[string]int
	var checkBlock func([]ast.Stmt, []token.Token, *ast.Expr) bool
	stop := func() bool { return query == nil && m.diagnosticLimitReached() }
	// Editor queries use the same flow facts as --check. No separate type
	// inference engine or evaluation is needed.
	checkValueFacts := m.check != nil
	trackEnumProof := query == nil && m.hasEnums
	trackFacts := checkValueFacts || trackEnumProof
	var enumParams map[string]*enumType
	var facts map[string]localValueFact
	contractFn := fn
	seedContractParameters := func(target *function) {
		if !checkValueFacts {
			return
		}
		for _, c := range target.contracts {
			if query != nil && ambiguousContractAlias(target.ambiguousImports, c.kind) {
				continue
			}
			name := target.decl.Params[c.slot].Text
			p := proofFromContract(c.record, c.enum, c.kind, c.timestamp)
			if p != (nominalProof{}) && name != "_" {
				if facts == nil {
					facts = make(map[string]localValueFact)
				}
				facts[name] = localValueFact{record: p.record, enum: p.enum, other: p.other}
			}
		}
	}
	if trackEnumProof {
		enumParams = enumParameterProofs(fn)
	}
	if receiver := fn.pkg.records[fn.decl.Receiver.Text]; receiver != nil &&
		(checkValueFacts || trackEnumProof && receiver.fieldEnums != nil) {
		facts = map[string]localValueFact{"self": {record: receiver}}
	}
	seedContractParameters(fn)
	var loopWrites map[string]bool
	var loopDepth int
	if trackFacts {
		loopWrites = checkLoopWrites(fn.decl.Body)
	}
	checkExpr := func(root *ast.Expr) nominalProof {
		if root == nil || stop() {
			return nominalProof{}
		}
		var rootRecord *recordType
		nominalNodes := make([]nominalNode, 0, 4)
		type baseProof struct {
			base *ast.Expr
			want *recordType
		}
		var literalBases map[*ast.Expr]baseProof
		checkBaseKind := func(proof baseProof, got *recordType) {
			if got != nil && got != proof.want {
				m.report(invalidRecordUpdateBase(proof.base, proof.want, "a different record declaration ("+got.updateLabel()+")"))
			}
		}
		// The parser can build long left-associated chains. Walk expression
		// nodes iteratively so validation doesn't recurse down those chains.
		pending := []*ast.Expr{root}
		for len(pending) != 0 && !stop() {
			last := len(pending) - 1
			e := pending[last]
			pending = pending[:last]
			if typedJSONEnabled {
				if proof, handled := m.bindTypedJSONCall(fn, e, visible); handled {
					if query != nil {
						callee := e.Args[0]
						alias := callee.Args[0].Text
						query.linkNative(callee.At, callee.Text, fn.imports[alias], alias)
					}
					if checkValueFacts {
						nominalNodes = append(nominalNodes, nominalNode{expr: e, proof: proof})
					}
					// The type operand is resolved by the linker, never a lexical expression.
					if e.Args[0].Text == "Schema" {
						if len(e.Args) == 3 {
							pending = append(pending, e.Args[2])
						}
					} else if len(e.Args) >= 2 {
						pending = append(pending, e.Args[1])
					}
					continue
				}
				if m.rejectTypedJSONMember(fn, e, visible) {
					if query != nil {
						alias := e.Args[0].Text
						query.linkNative(e.At, e.Text, fn.imports[alias], alias)
					}
					continue
				}
			}
			if e.Kind == "closure" {
				compactEligible = false
				template := m.newFunction(*e.Lambda, fn.pkg, fn.imports, fn.importSites, fn.ambiguousImports)
				template.anonymous = true
				// A single return statement cannot introduce lexical bindings.
				// Its arguments and captured snapshot are already available in
				// the call frame. Reuse the ordinary no-locals execution path
				// without allocating an empty scope for every callback.
				template.noLocals = len(template.decl.Body) == 1 && template.decl.Body[0].Kind == "ret"
				scope := captureScope{}
				if m.check == nil {
					if m.closures == nil {
						m.closures = make(map[*ast.Expr]*closurePlan)
					}
					scope.plan = &closurePlan{fn: template}
					scope.seen = make(map[string]bool)
					m.closures[e] = scope.plan
				}
				if owners == nil {
					owners = make(map[string]int)
				}
				scopes = append(scopes, scope)
				if trackFacts {
					savedFacts, savedWrites, savedDepth, savedEnums, savedFn := facts, loopWrites, loopDepth, enumParams, contractFn
					contractFn = template
					enumParams = enumParameterProofs(template)
					facts, loopWrites, loopDepth = nil, checkLoopWrites(e.Lambda.Body), 0
					seedContractParameters(template)
					checkBlock(e.Lambda.Body, e.Lambda.Params, nil)
					facts, loopWrites, loopDepth, enumParams, contractFn = savedFacts, savedWrites, savedDepth, savedEnums, savedFn
				} else {
					checkBlock(e.Lambda.Body, e.Lambda.Params, nil)
				}
				scopes = scopes[:len(scopes)-1]
				continue
			}
			if e.Kind == "record" {
				kind := m.validateRecordLiteral(fn, e, query)
				if kind != nil && m.embedded != nil && m.embedded.host != nil {
					m.checkHostRecordLiteral(e, fn, kind)
				}
				if trackFacts && e == root {
					rootRecord = kind
				}
				if checkValueFacts {
					nominalNodes = append(nominalNodes, nominalNode{expr: e, proof: nominalProof{record: kind}})
					if proof, ok := literalBases[e]; ok {
						checkBaseKind(proof, kind)
					}
					if base, _ := recordLiteralParts(e); base != nil && kind != nil {
						source := base.Args[0]
						proof := baseProof{base, kind}
						switch source.Kind {
						case "record":
							if literalBases == nil {
								literalBases = make(map[*ast.Expr]baseProof)
							}
							literalBases[source] = proof
						case "identifier":
							fact := facts[source.Text]
							if !(fact.loopDepth < loopDepth && loopWrites[source.Text]) {
								checkBaseKind(proof, fact.record)
							}
						default:
							if label := knownNonRecordLiteral(source); label != "" {
								m.report(invalidRecordUpdateBase(base, kind, label))
							}
						}
					}
				}
				for i := len(e.Args) - 1; i >= 1; i-- {
					pending = append(pending, e.Args[i].Args[0])
				}
				continue
			}
			if query != nil && query.completion != nil && e.Text == completionMarker &&
				e.At.Point() == query.at {
				query.completion.capture(e, fn, visible, ambiguous)
				// Keep walking member receivers, including calls and nested fields,
				// so their proven record type is available on the second pass.
				if e.Kind != "member" {
					return nominalProof{}
				}
			}
			if m.hasEnums && e.Kind == "member" {
				if value, handled := m.resolveEnumVariant(fn, e, visible, query, false); handled {
					if checkValueFacts && value != nil {
						nominalNodes = append(nominalNodes, nominalNode{expr: e, proof: nominalProof{enum: value.kind}})
					}
					continue
				}
			}
			if checkValueFacts && (e.Kind == "member" || (e.Kind == "binary" || e.Kind == "membership" || e.Kind == "range" || e.Kind == "halfOpenRange" || e.Kind == "unary" || e.Kind == "index")) {
				nominalNodes = append(nominalNodes, nominalNode{expr: e})
			}
			if m.check == nil && e.Kind == "call" {
				callee := e.Args[0]
				if callee.Kind == "member" && callee.Args[0].Kind == "identifier" {
					alias := callee.Args[0].Text
					if _, local := visible[alias]; !local {
						if mod := fn.imports[alias]; mod != nil {
							if (mod.name == "set" && callee.Text == "Add") || (mod.name == "list" && callee.Text == "Append") {
								if native := mod.native[callee.Text]; native != nil && mod.funcs[callee.Text] == nil {
									if m.knownCalls == nil {
										m.knownCalls = make(map[*ast.Expr]any)
									}
									if mod.callModes[callee.Text] == nativeLine {
										m.knownCalls[e] = lineBuiltin(native)
									} else {
										m.knownCalls[e] = native
									}
								}
							}
						}
					}
				}
			}
			if query == nil {
				if m.embedded != nil && m.embedded.host != nil {
					switch e.Kind {
					case "call":
						m.checkHostCall(e, fn, visible)
					case "member":
						m.hostFunctionAt(e, fn, visible)
					}
				}
				m.checkFormatLiteral(e, fn, visible)
				if m.check != nil {
					m.checkPatternLiteral(e, fn, visible)
					m.checkJSONPathLiteral(e, fn, visible)
					if e.Kind == "call" {
						target := m.checkCallArity(e, fn, visible)
						var native nativeCallFacts
						if target == nil {
							native = m.nativeCallRule(e.Args[0], fn, visible)
						}
						proof := datetimeCallProof(e, fn, visible)
						if typedJSONEnabled {
							if p := typedJSONCallProof(e, fn, visible); p != (nominalProof{}) {
								proof = p
							}
						}
						if native.returnsResult {
							proof.other = "Result"
						}
						// Annotated calls, known natives and potential methods need a second visit.
						if native.rule != "" || target != nil && (len(target.contracts) != 0 || target.decl.Return != nil) ||
							target == nil && e.Args[0].Kind == "member" {
							nominalNodes = append(nominalNodes, nominalNode{expr: e, target: target, proof: proof, rule: native.rule})
						}
					}
					m.checkLiteralArithmetic(e)
				}
			}
			if query != nil && e.Kind == "call" {
				target := directCallTarget(e.Args[0], fn, visible)
				if target != nil && target.decl.Return != nil || target == nil && e.Args[0].Kind == "member" {
					nominalNodes = append(nominalNodes, nominalNode{expr: e, target: target})
				}
			}
			if m.check != nil && e.Kind == "member" && len(e.Args) > 0 && e.Args[0].Kind == "identifier" {
				alias := e.Args[0].Text
				if imported, ok := fn.imports[alias]; ok {
					if _, shadowed := visible[alias]; !shadowed {
						target := imported.funcs[e.Text]
						if query != nil {
							if target != nil && exported(e.Text) && !fn.ambiguousImports[alias] && !imported.ambiguous[e.Text] {
								query.link(e.At, e.Text, target.decl.Name.At, target)
							} else if target == nil && exported(e.Text) && !fn.ambiguousImports[alias] {
								query.linkNative(e.At, e.Text, imported, alias)
							}
						} else if !imported.partial {
							_, native := imported.native[e.Text]
							if !exported(e.Text) || (target == nil && !native) {
								m.report(m.missingExport(e, imported, fmt.Sprintf("%s does not export %s", alias, e.Text)))
							}
						}
					}
				}
			}
			if e.Kind == "identifier" {
				if e.Text == "_" {
					m.bindingError(e.At, "undefined name _ (discard cannot be read)")
					continue
				}
				declaration, local := visible[e.Text]
				if local && m.check == nil && len(scopes) > 0 {
					// Intermediate closures carry scalars needed to create a
					// nested closure, even when they do not read them directly.
					for i := len(scopes) - 1; i >= owners[e.Text]; i-- {
						scope := &scopes[i]
						if scope.seen[e.Text] {
							break
						}
						scope.seen[e.Text] = true
						scope.plan.names = append(scope.plan.names, captureRef{name: e.Text, at: e.At})
					}
				}
				_, imported := fn.imports[e.Text]
				function := fn.pkg.funcs[e.Text]
				_, builtin := core[e.Text]
				if query != nil {
					if local && ambiguous[e.Text] == 0 {
						query.link(e.At, e.Text, declaration, nil)
					} else if !local && !imported && function != nil && !fn.pkg.ambiguous[e.Text] {
						query.link(e.At, e.Text, function.decl.Name.At, function)
					} else if !local && !imported && function == nil && builtin && !fn.pkg.partial && !fn.pkg.ambiguous[e.Text] && !fn.ambiguousImports[e.Text] {
						query.linkNative(e.At, e.Text, nil, "")
					}
				} else if !local && !imported && function == nil && !builtin {
					m.report(&token.Diagnostic{At: e.At, Range: token.WordSpan(e.At, e.Text), Code: token.UndefinedName,
						Message: fmt.Sprintf("undefined name %s", e.Text), Hint: nameHint(e.Text, visible, fn)})
				}
			}
			// Tell the inner member's diagnostic that a member is read from it,
			// for this walk and for a later run.
			if e.Kind == "member" && e.Args[0].Kind == "member" {
				e.Args[0].StringValue = true
			}
			for i := len(e.Args) - 1; i >= 0; i-- {
				pending = append(pending, e.Args[i])
			}
		}
		if checkValueFacts {
			return m.checkNominalExpr(root, nominalNodes, contractFn, func(name string) nominalProof {
				fact := facts[name]
				if query != nil && ambiguous[name] != 0 {
					return nominalProof{}
				}
				if fact.loopDepth < loopDepth && loopWrites[name] {
					return nominalProof{}
				}
				kind := enumParams[name]
				if kind == nil {
					kind = fact.enum
				}
				return nominalProof{record: fact.record, enum: kind, other: fact.other}
			})
		}
		return nominalProof{record: rootRecord}
	}
	// Entry, read-only field and direct named-call return contracts qualify.
	// Mutable local proofs are discarded after writes and on potential loop backedges.
	enumSubject := func(e *ast.Expr) *enumType {
		if !trackEnumProof {
			return nil
		}
		safe := func(name string, depth int) bool { return depth >= loopDepth || !loopWrites[name] }
		if e.Kind == "identifier" {
			fact := facts[e.Text]
			if fact.enumContract && safe(e.Text, fact.loopDepth) {
				return fact.enum
			}
			if safe(e.Text, 0) {
				return enumParams[e.Text]
			}
			return nil
		}
		if e.Kind == "call" {
			// A successfully returned value must satisfy the declared
			// contract. Dynamic callees and shadowed names carry no proof.
			target := directCallTarget(e.Args[0], fn, visible)
			if target != nil && len(target.decl.Params) == len(e.Args)-1 {
				return target.returnEnum
			}
			return nil
		}
		if e.Kind != "member" {
			return nil
		}
		base := e.Args[0]
		var record *recordType
		switch base.Kind {
		case "identifier":
			fact := facts[base.Text]
			if safe(base.Text, fact.loopDepth) {
				record = fact.record
			}
		case "record":
			target := base.Args[0]
			if target.Kind == "identifier" {
				record = fn.pkg.records[target.Text]
			} else if imported := fn.imports[target.Args[0].Text]; imported != nil && exported(target.Text) {
				record = imported.records[target.Text]
			}
		}
		if record != nil {
			if slot, ok := record.slots[e.Text]; ok {
				return record.fieldEnums[slot]
			}
		}
		return nil
	}
	// Return whether the block can reach its end. This is intentionally
	// structural: no constant folding, call analysis or loop prediction.
	checkBlock = func(stmts []ast.Stmt, bindings []token.Token, guard *ast.Expr) bool {
		fallsThrough := true
		reportedDead := false
		var exitsAt token.Pos
		var exitKind string
		var introduced, invalidated []string
		floor := liveLocals
		bind := func(name token.Token, peers []token.Token) {
			if name.Text == "_" {
				return
			}
			if prior, exists := visible[name.Text]; exists {
				if query != nil {
					ambiguous[name.Text]++
					invalidated = append(invalidated, name.Text)
				}
				m.bindingError(name.At, "binding %q would shadow a visible local (declared at %d:%d); use a different name or assign with =", name.Text, prior.Line, prior.Column)
				return
			}
			// During checking, keep the invalid local in scope to avoid errors
			// based on treating references to it as uses of the import.
			if m.rejectImportShadow(fn, name, visible, peers) && query != nil {
				ambiguous[name.Text]++
				invalidated = append(invalidated, name.Text)
			}
			visible[name.Text] = name.At
			if compactEligible {
				liveLocals++
				if liveLocals > peakLocals {
					peakLocals = liveLocals
				}
				if peakLocals > compactWidth {
					compactEligible = false
				}
			}
			if len(scopes) != 0 {
				owners[name.Text] = len(scopes)
			}
			introduced = append(introduced, name.Text)
		}
		for _, name := range bindings {
			bind(name, bindings)
		}
		checkExpr(guard)
		if checkValueFacts && guard != nil {
			m.checkBooleanLiteral(guard)
		}
		for _, s := range stmts {
			if stop() {
				break
			}
			if !fallsThrough && !reportedDead && query == nil {
				at := unreachableStart(s)
				m.report(&token.Diagnostic{At: at, Range: token.Between(at, token.Point{Line: int32(at.Line), Column: int32(at.Column + 1)}), Code: token.UnreachableCode,
					Message: "unreachable statement after " + exitKind,
					Hint:    fmt.Sprintf("Execution leaves this block at line %d.", exitsAt.Line)})
				reportedDead = true
			}
			if s.Kind == "assign" && s.Names[0].Text != "_" {
				name := s.Names[0]
				if declaration, ok := visible[name.Text]; !ok {
					if s.Op != "" {
						m.report(&token.Diagnostic{At: name.At, Range: name.Span(), Code: token.UndefinedName,
							Message: fmt.Sprintf("compound assignment to undeclared local %q; use let to declare it", name.Text)})
					} else {
						m.bindingError(name.At, "assignment to undeclared local %q; use let to declare it", name.Text)
					}
				} else if owners[name.Text] < len(scopes) {
					m.report(&token.Diagnostic{At: name.At, Range: name.Span(), Code: token.InvalidCapture,
						Message: fmt.Sprintf("captured name %q is read-only", name.Text),
						Hint:    "Declare a new local if you need a mutable copy."})
				} else if query != nil && ambiguous[name.Text] == 0 {
					query.link(name.At, name.Text, declaration, nil)
				}
			}
			checkExpr(s.Target)
			if s.Kind == "forCondition" {
				loopDepth++
			}
			kindOfValue := checkExpr(s.Value)
			if checkValueFacts && (s.Kind == "if" || s.Kind == "forCondition") && s.Value != nil {
				m.checkBooleanLiteral(s.Value)
			}
			if s.Kind == "forCondition" {
				loopDepth--
			}
			if trackFacts && s.Kind == "assign" {
				// The right-hand side sees the prior value. Never infer
				// a new type for a mutable binding from an assignment.
				delete(facts, s.Names[0].Text)
				delete(enumParams, s.Names[0].Text)
			}
			// Visit every branch even if another can fall through, so
			// independent diagnostics and editor bindings still work.
			next := true
			kind := s.Kind
			switch s.Kind {
			case "ret":
				// Only whole direct returns may cache a named function.
				// Exclude loop bodies, which consume return signals themselves.
				if e := s.Value; tailEnabled && m.check == nil && len(scopes) == 0 && loopDepth == 0 &&
					e != nil && e.Kind == "call" && len(e.Args)-1 == len(fn.decl.Params) && e.Args[0].Kind == "identifier" &&
					!fn.anonymous && fn.decl.Receiver.Text == "" && directCallTarget(e.Args[0], fn, visible) == fn {
					if m.knownCalls == nil {
						m.knownCalls = make(map[*ast.Expr]any)
					}
					m.knownCalls[e] = fn
				}
				if checkValueFacts && contractFn.decl.Return != nil {
					want := proofFromContract(contractFn.returnRecord, contractFn.returnEnum, contractFn.decl.Return.Type.Text, contractFn.returnTimestamp)
					if want != (nominalProof{}) || typedJSONEnabled && contractFn.typedReturn.typedShapeKnown() {
						if s.Value == nil {
							m.report(returnContractDiagnostic(contractFn, s.At, s.ReturnKeyword(), "no value returned"))
						} else if kindOfValue.other != "Function" && returnTypedJSONMismatch(contractFn, want, kindOfValue) {
							m.report(returnContractDiagnostic(contractFn, s.At, s.ReturnKeyword(), "got "+kindOfValue.label()))
						}
					}
				}
				if checkValueFacts && s.Value != nil {
					switch s.Value.Kind {
					case "closure":
						m.report(closureReturnDiagnostic(s.Value))
					case "identifier":
						fact := facts[s.Value.Text]
						if fact.closure && !(fact.loopDepth < loopDepth && loopWrites[s.Value.Text]) {
							m.report(closureReturnDiagnostic(s.Value))
						}
					}
				}
				next = false
			case "break", "continue":
				next = false
			case "let":
				name := s.Names[0]
				// Resolve before introducing the binding: the initializer
				// can call a package function with the same name.
				var returnEnum *enumType
				if trackEnumProof && s.Value.Kind == "call" {
					returnEnum = enumSubject(s.Value)
					if returnEnum != nil {
						kindOfValue.enum = returnEnum
					}
				}
				bind(name, bindings)
				// A direct local can retain its proven outer kind. Retain the
				// existing conservative nominal alias rules; built-in aliases
				// have independent bindings and cannot change outer kind via
				// collection mutation. Reassignment still kills the fact.
				builtinFact := checkValueFacts && (knownReturnContract(kindOfValue.other) || kindOfValue.other == "null" || kindOfValue.other == "range")
				if trackFacts && (s.Value.Kind != "identifier" || builtinFact) &&
					(kindOfValue.record != nil || kindOfValue.enum != nil || builtinFact || checkValueFacts &&
						(s.Value.Kind == "closure" || kindOfValue.other == timestampContractLabel || kindOfValue.other == "Result")) &&
					name.Text != "_" && visible[name.Text] == name.At && fn.imports[name.Text] == nil {
					if facts == nil {
						facts = make(map[string]localValueFact)
					}
					facts[name.Text] = localValueFact{
						record: kindOfValue.record, enum: kindOfValue.enum, other: kindOfValue.other, closure: s.Value.Kind == "closure", enumContract: returnEnum != nil, loopDepth: loopDepth,
					}
				}
			case "letTuple":
				for _, name := range s.Names {
					if stop() {
						break
					}
					bind(name, s.Names)
				}
			case "if":
				a := checkBlock(s.Body, nil, nil)
				b := checkBlock(s.Else, nil, nil)
				next = a || b
				kind = "if branches that always exit"
			case "match":
				a := checkBlock(s.Match.Success.Body, s.Match.Success.Names, nil)
				b := checkBlock(s.Match.Failure.Body, s.Match.Failure.Names, nil)
				next = a || b
				kind = "match arms that always exit"
			case "matchValue":
				m.validateCases(fn, s, enumSubject, visible, query)
				next = false
				for _, arm := range s.Cases {
					if stop() {
						break
					}
					next = checkBlock(arm.Body, arm.Names, arm.Guard) || next
				}
				if s.Else != nil {
					next = checkBlock(s.Else, nil, nil) || next
				}
				kind = "match arms that always exit"
			case "for":
				loopDepth++
				checkBlock(s.Body, s.Names, nil)
				loopDepth--
			case "forCondition":
				loopDepth++
				checkBlock(s.Body, nil, nil)
				loopDepth--
			}
			if fallsThrough && !next {
				fallsThrough, exitsAt, exitKind = false, s.At, kind
			}
		}
		for _, name := range introduced {
			delete(visible, name)
			delete(owners, name)
			delete(facts, name)
		}
		for _, name := range invalidated {
			ambiguous[name]--
		}
		liveLocals = floor
		return fallsThrough
	}
	fallsThrough := checkBlock(fn.decl.Body, nil, nil)
	if fallsThrough && checkValueFacts && fn.decl.Return != nil &&
		(proofFromContract(fn.returnRecord, fn.returnEnum, fn.decl.Return.Type.Text, fn.returnTimestamp) != (nominalProof{}) || typedJSONEnabled && fn.typedReturn.typedShapeKnown()) &&
		!m.diagnosticLimitReached() && definiteReturnFallthrough(fn.decl.Body) {
		m.report(returnContractDiagnostic(fn, fn.decl.Return.Close, "}", "no value returned"))
	}
	fn.compactLocals = compactEligible && peakLocals > 0
	fn.noLocals = compactEligible && peakLocals == 0
}

// An assignment's AST position may refer to the operator, not where the
// statement starts. Point at the left-hand side instead.
func unreachableStart(s ast.Stmt) token.Pos {
	switch s.Kind {
	case "assign":
		return s.Names[0].At
	case "indexAssign":
		if s.Target.Range.Valid() {
			return token.Pos{File: s.At.File, Line: int(s.Target.Range[0]), Column: int(s.Target.Range[1])}
		}
	}
	return s.At
}

// Import aliases are visible throughout their source file. They are not
// reserved in other files, even those belonging to the same package.
func (m *machine) rejectImportShadow(fn *function, name token.Token, visible map[string]token.Pos, peers []token.Token) bool {
	prior, exists := fn.importSites[name.Text]
	if !exists {
		return false
	}
	occupied := func(candidate string) bool {
		if _, ok := visible[candidate]; ok {
			return true
		}
		if _, ok := fn.imports[candidate]; ok {
			return true
		}
		for _, peer := range peers {
			if peer.Text == candidate {
				return true
			}
		}
		return fn.pkg.funcs[candidate] != nil || core[candidate] != nil
	}
	replacement := name.Text + "_"
	for occupied(replacement) {
		replacement += "_"
	}
	where := fmt.Sprintf("imported at %d:%d", prior.Line, prior.Column)
	if prior.File == replFile {
		where = "imported earlier in this session"
	}
	m.report(&token.Diagnostic{
		At: name.At, Range: name.Span(), Code: token.ImportShadow,
		Message: fmt.Sprintf("binding %q would shadow an import alias (%s)", name.Text, where),
		Hint:    fmt.Sprintf("Rename the binding to %q.", replacement),
	})
	return true
}

func returnTypedJSONMismatch(fn *function, want, got nominalProof) bool {
	if typedJSONEnabled {
		if handled, mismatch := fn.typedReturn.typedProofMismatch(got); handled {
			return mismatch
		}
	}
	return want.mismatch(got)
}
