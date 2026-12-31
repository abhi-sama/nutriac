//go:build nutria_experimental_workspace

package nutria

import (
	"context"
	"github.com/nutria-lang/nutriac/compiler"
)

type WorkspaceSnapshotOptions = compiler.WorkspaceSnapshotOptions
type WorkspaceSnapshot = compiler.WorkspaceSnapshot
type WorkspaceInputEntry = compiler.WorkspaceInputEntry
type WorkspaceRunOptions = compiler.WorkspaceRunOptions
type WorkspaceLimits = compiler.WorkspaceLimits
type WorkspaceResult = compiler.WorkspaceResult
type WorkspaceManifest = compiler.WorkspaceManifest
type WorkspaceOutputEntry = compiler.WorkspaceOutputEntry

const (
	MaxWorkspaceInputFiles         = compiler.MaxWorkspaceInputFiles
	MaxWorkspaceListingEntries     = compiler.MaxWorkspaceListingEntries
	MaxWorkspaceListingDirectories = compiler.MaxWorkspaceListingDirectories
)

// WorkspaceListingDigest computes the shared canonical listing SHA-256 and
// encoded byte size without mutating names. It does not grant read authority.
func WorkspaceListingDigest(names []string) (string, int) {
	return compiler.WorkspaceListingDigest(names)
}

func SealWorkspace(options WorkspaceSnapshotOptions) (*WorkspaceSnapshot, error) {
	return compiler.SealWorkspace(options)
}
func RunWorkspace(ctx context.Context, snapshot *WorkspaceSnapshot, options WorkspaceRunOptions) (*WorkspaceResult, error) {
	return compiler.RunWorkspace(ctx, snapshot, options)
}

type WorkspacePublicationRequest = compiler.WorkspacePublicationRequest
type WorkspaceApprover = compiler.WorkspaceApprover
type WorkspacePublicationPolicy = compiler.WorkspacePublicationPolicy

// PublishWorkspace atomically publishes a sealed tree to a fresh destination
// on Linux or macOS, after explicit runner authorization. The trusted runner
// must serialize parent/ancestor moves through commit and ensure exclusive
// publisher control over staging entries and their contents from creation
// through rename or failure cleanup. It must exclude concurrent staging
// maintenance or other actors able to replace or modify these entries.
// The source identity check and name-based exclusive rename are not atomic together.
func PublishWorkspace(ctx context.Context, r *WorkspaceResult, destination string, approve WorkspaceApprover) error {
	return compiler.PublishWorkspace(ctx, r, destination, approve)
}
