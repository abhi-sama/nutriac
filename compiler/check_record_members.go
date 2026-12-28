package compiler

import "github.com/nutria-lang/nutriac/ast"

type localValueFact struct {
	record       *recordType
	enum         *enumType
	other        string
	closure      bool
	enumContract bool // proven by a named function’s explicit return contract
	loopDepth    int
}

func (m *machine) checkRecordMember(e *ast.Expr, kind *recordType) nominalProof {
	if kind != nil {
		if slot, ok := kind.slots[e.Text]; ok {
			return proofFromContract(kind.fieldRecords[slot], kind.fieldEnums[slot], kind.fields[slot].Contract.Text, kind.fieldTimestamps[slot])
		}
		if kind.methods[e.Text] == nil {
			m.report(missingRecordMember(e, kind))
		}
	}
	return nominalProof{}
}

// A loop may revisit an access after an assignment that occurs later in its
// body. Screen such names out before walking the body or a repeated condition.
// This deliberately does not compute per-loop dataflow. A name assigned in
// any loop is treated conservatively in all loops of this function.
func checkLoopWrites(stmts []ast.Stmt) map[string]bool {
	var writes map[string]bool
	var walk func([]ast.Stmt, bool)
	walk = func(stmts []ast.Stmt, inLoop bool) {
		for _, s := range stmts {
			if inLoop && s.Kind == "assign" {
				if writes == nil {
					writes = make(map[string]bool)
				}
				writes[s.Names[0].Text] = true
			}
			walk(s.Body, inLoop || s.Kind == "for" || s.Kind == "forCondition")
			walk(s.Else, inLoop)
			if s.Match != nil {
				walk(s.Match.Success.Body, inLoop)
				walk(s.Match.Failure.Body, inLoop)
			}
			for _, arm := range s.Cases {
				walk(arm.Body, inLoop)
			}
		}
	}
	walk(stmts, false)
	return writes
}
