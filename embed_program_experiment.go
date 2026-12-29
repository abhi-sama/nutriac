//go:build nutria_experimental_prepared_program

package nutria

import (
	"context"

	"github.com/nutria-lang/nutriac/compiler"
)

// Experimental reusable programs are available only with the explicit
// nutria_experimental_prepared_program build tag.
type Program = compiler.Program
type CompileOptions = compiler.CompileOptions
type ProgramRunOptions = compiler.ProgramRunOptions
type ProgramResult = compiler.ProgramResult
type ProgramStats = compiler.ProgramStats
type ProgramHostModule = compiler.ProgramHostModule
type ProgramHostFunction = compiler.ProgramHostFunction
type HostCallback = compiler.HostCallback

// Compile checks and links in-memory code, without granting authority or
// running policy. Every Program.Run invocation uses fresh options and state.
func Compile(ctx context.Context, opts CompileOptions) (*Program, error) {
	return compiler.CompileProgram(ctx, opts)
}
