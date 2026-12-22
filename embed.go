// Package nutria runs capability-scoped Nutria scripts inside a Go program.
package nutria

import (
	"context"

	"github.com/nutria-lang/nutriac/compiler"
	"github.com/nutria-lang/nutriac/token"
)

// RunOptions specifies the capabilities for one embedded run.
type RunOptions = compiler.EmbeddedOptions

// CreateFS is the trusted create-only output adapter supplied by the Go host.
type CreateFS = compiler.CreateFS

// Host module registration types for explicitly granted Go callbacks.
type HostModule = compiler.HostModule
type HostRecord = compiler.HostRecord
type HostField = compiler.HostField
type HostFunction = compiler.HostFunction
type HostResult = compiler.HostResult
type HostGrant = compiler.HostGrant
type HostSignature = compiler.HostSignature

// CheckHost checks the embedded source against the host registry without
// calling any provider. It returns declarations, not inferred effects.
func CheckHost(ctx context.Context, options RunOptions) ([]HostSignature, error) {
	return compiler.CheckEmbeddedHost(ctx, options)
}

// Diagnostic describes a Nutria failure. Use errors.As to read its stable Code
// and its At position, if present. A zero position indicates a host option
// error. Cancellation and deadlines are reported via the context errors.
type Diagnostic = token.Diagnostic

// Run executes one source string. It starts fresh and never discovers packages
// or reads script data from the host filesystem on its own.
func Run(ctx context.Context, options RunOptions) error {
	return compiler.RunEmbedded(ctx, options)
}
