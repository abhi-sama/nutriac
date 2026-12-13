// Package nutria runs capability-scoped Nutria scripts inside a Go program.
package nutria

import (
	"context"

	"github.com/nutria-lang/nutriac/compiler"
)

// RunOptions specifies the capabilities for one embedded run.
type RunOptions = compiler.EmbeddedOptions

// CreateFS is the trusted create-only output adapter supplied by the Go host.
type CreateFS = compiler.CreateFS

// Run executes one source string. It starts fresh and never discovers packages
// or reads script data from the host filesystem on its own.
func Run(ctx context.Context, options RunOptions) error {
	return compiler.RunEmbedded(ctx, options)
}
