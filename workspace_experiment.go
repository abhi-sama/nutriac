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

func SealWorkspace(options WorkspaceSnapshotOptions) (*WorkspaceSnapshot, error) {
	return compiler.SealWorkspace(options)
}
func RunWorkspace(ctx context.Context, snapshot *WorkspaceSnapshot, options WorkspaceRunOptions) (*WorkspaceResult, error) {
	return compiler.RunWorkspace(ctx, snapshot, options)
}

type WorkspacePublicationRequest = compiler.WorkspacePublicationRequest
type WorkspaceApprover = compiler.WorkspaceApprover
type WorkspacePublicationPolicy = compiler.WorkspacePublicationPolicy

func PublishWorkspace(ctx context.Context, r *WorkspaceResult, destination string, approve WorkspaceApprover) error {
	return compiler.PublishWorkspace(ctx, r, destination, approve)
}
