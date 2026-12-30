//go:build nutria_experimental_workspace && !linux && !darwin

package compiler

import (
	"context"
	"fmt"
)

func publishWorkspaceNative(_ context.Context, _ *WorkspaceResult, _ string, _ WorkspaceApprover) error {
	return fmt.Errorf("native workspace publication requires Linux or macOS")
}
