//go:build !nutria_experimental_typed_json

package compiler

import (
	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

type typedJSONContractState struct{}
type typedJSONRecordState struct{}
type typedJSONLiteralState struct{}

func (*typedJSONLiteralState) checkLaterCalls([]*ast.Expr) {}
func (typedJSONLiteralState) needsRecheck() bool           { return false }

func (*machine) linkTypedJSONContract(*module, map[string]*module, token.Token) (typedJSONContractState, bool) {
	return typedJSONContractState{}, false
}
func (*machine) linkTypedJSONField(*recordType, int, map[string]*module) bool { return false }
func (*machine) finalizeTypedJSONRecords(*module, []*ast.Program)             {}
func (*machine) typedJSONParamMatches(parameterContract, token.Pos, any) (bool, bool) {
	return false, false
}
func (*machine) typedJSONReturnMatches(*function, token.Pos, any) (bool, bool) { return false, false }
func (*machine) typedJSONFieldMatches(*recordType, int, token.Pos, any) (bool, bool) {
	return false, false
}
func (*machine) typedJSONUpdateFields(*recordValue, token.Pos) {}
func typedJSONRichRecord(*recordType) bool                     { return false }
func typedJSONOuterProof(string) string                        { return "" }
func (*machine) bindTypedJSONCall(*function, *ast.Expr, map[string]token.Pos) (nominalProof, bool) {
	return nominalProof{}, false
}
func (*machine) rejectTypedJSONMember(*function, *ast.Expr, map[string]token.Pos) bool { return false }
func typedJSONCallProof(*ast.Expr, *function, map[string]token.Pos) nominalProof {
	return nominalProof{}
}
func (*machine) checkTypedJSONCallOperands(*ast.Expr, *function, nominalProof, func(*ast.Expr) nominalProof) {
}
func (typedJSONContractState) typedShapeLabel(fallback string) string       { return fallback }
func (typedJSONContractState) typedShapeKnown() bool                        { return false }
func (typedJSONContractState) typedProofMismatch(nominalProof) (bool, bool) { return false, false }
func (*recordType) typedFieldLabel(_ int, fallback string) string           { return fallback }
func (*recordType) typedFieldProofMismatch(int, nominalProof) (bool, bool)  { return false, false }

func (*machine) checkTypedJSONRecordFieldLiteral(*recordType, int, *ast.Expr, func(*ast.Expr) nominalProof) {
}
