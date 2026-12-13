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

// Diagnostic describes a Nutria failure. Use errors.As to read its stable Code
// and its At position, if present. A zero position indicates a host option
// error. Cancellation and deadlines are reported via the context errors.
type Diagnostic = token.Diagnostic

// Run executes one source string. It starts fresh and never discovers packages
// or reads script data from the host filesystem on its own.
func Run(ctx context.Context, options RunOptions) error {
	return compiler.RunEmbedded(ctx, options)
}
