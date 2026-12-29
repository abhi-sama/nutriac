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

type ProgramRecord = compiler.ProgramRecord
type ProgramEnum = compiler.ProgramEnum
type ProgramTuple = compiler.ProgramTuple
type ProgramResultValue = compiler.ProgramResultValue
type ProgramDict = compiler.ProgramDict
type ProgramDictEntry = compiler.ProgramDictEntry
type ProgramDescriptor = compiler.ProgramDescriptor
type ProgramBuildIdentity = compiler.ProgramBuildIdentity
type ProgramEntrypoint = compiler.ProgramEntrypoint
type ProgramParameter = compiler.ProgramParameter
type ProgramRecordSchema = compiler.ProgramRecordSchema
type ProgramEnumSchema = compiler.ProgramEnumSchema

const (
	ProgramValueMaxDepth = compiler.ProgramValueMaxDepth
	ProgramValueMaxNodes = compiler.ProgramValueMaxNodes
	ProgramValueMaxBytes = compiler.ProgramValueMaxBytes
)

// Compile checks and links in-memory code, without granting authority or
// running policy. Every Program.Run invocation uses fresh options and state.
func Compile(ctx context.Context, opts CompileOptions) (*Program, error) {
	return compiler.CompileProgram(ctx, opts)
}
