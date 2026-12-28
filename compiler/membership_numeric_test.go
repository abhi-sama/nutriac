//go:build nutria_experimental_numeric_storage

package compiler

import (
	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
	"testing"
)

func TestMembershipCompactStorage(t *testing.T) {
	at := token.Pos{Line: 1, Column: 1}
	e := &ast.Expr{At: at, Args: []*ast.Expr{{At: at}, {At: at}}}
	xs := newNumericList(loopInt, []uint64{400, 500, 600})
	m := machine{}
	if !m.membership(e, int64(500), xs) || m.steps != 2 || xs.rawNumbers() == nil || xs.boxed != nil {
		t.Fatalf("compact hit: %d", m.steps)
	}
	if m.membership(e, float64(500), xs) || m.steps != 5 || xs.rawNumbers() == nil || xs.boxed != nil {
		t.Fatalf("compact mixed kind miss: %d", m.steps)
	}
}
