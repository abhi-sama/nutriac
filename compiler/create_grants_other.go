//go:build !darwin && !linux

package compiler

import "github.com/nutria-lang/nutriac/token"

const nativeCreateAvailable = false

func (m *machine) createGrantedFile(at token.Pos, name string, _ []string, _ string) error {
	createDenied(at, name, false)
	return nil
}
