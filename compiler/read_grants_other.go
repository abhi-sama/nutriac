//go:build !darwin && !linux

package compiler

import (
	"io"

	"github.com/nutria-lang/nutriac/token"
)

// CheckReadGrantDirectories is a no-op where native grants are unsupported.
func CheckReadGrantDirectories(string, []string) *token.Diagnostic { return nil }

func (m *machine) openGrantedInput(at token.Pos, _ string, _ []string, _ int64) io.ReadCloser {
	readDenied(at, "granted native file reads are supported only on Linux and macOS")
	return nil
}
