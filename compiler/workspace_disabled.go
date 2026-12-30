//go:build !nutria_experimental_workspace

package compiler

import "github.com/nutria-lang/nutriac/token"

type workspaceExperimentState struct{}

func (m *machine) workspaceImport(_ string, _ token.Pos) (*module, bool) { return nil, false }

func (m *machine) workspaceRequireInput(_ token.Pos, _ string) {}
