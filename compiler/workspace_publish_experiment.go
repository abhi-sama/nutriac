//go:build nutria_experimental_workspace

package compiler

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// WorkspacePublicationRequest is a detached copy for a trusted runner. The
// authorization is for this exact manifest, fresh destination and parent
// descriptor identity. There is no guest-accessible authorization function.
type WorkspacePublicationRequest struct {
	Manifest                                    WorkspaceManifest
	ManifestSHA256, Destination, ParentIdentity string
}
type WorkspaceApprover func(context.Context, WorkspacePublicationRequest) error

// WorkspacePublicationPolicy supports unattended runner-owned approval.
// MaxFiles and MaxBytes must be positive and Extensions nonempty;
// MaxDirectories may be zero to permit flat output only. Extensions are exact
// lower-case ASCII suffixes of 2–32 bytes including the leading dot; policy
// cannot select a different destination.
type WorkspacePublicationPolicy struct {
	ExpectedProgram, ExpectedInputSnapshot string
	Destination                            string
	MaxFiles, MaxBytes, MaxDirectories     int
	Extensions                             []string
}

// ValidateWorkspaceExtensions rejects malformed policy configuration before a
// runner acquires inputs or executes a guest. Approve revalidates the policy.
func ValidateWorkspaceExtensions(exts []string) error {
	_, err := workspaceExtensions(exts)
	return err
}
func workspaceExtensions(exts []string) (map[string]bool, error) {
	if len(exts) == 0 {
		return nil, fmt.Errorf("missing publication extensions")
	}
	allowed := map[string]bool{}
	if len(exts) > 512 {
		return nil, fmt.Errorf("too many publication extensions")
	}
	for _, ext := range exts {
		if len(ext) < 2 || len(ext) > 32 || ext != strings.ToLower(ext) || !workspacePathValid("x"+ext, WorkspaceLimits{MaxPathBytes: 33, MaxDepth: 1}) || path.Ext("x"+ext) != ext {
			return nil, fmt.Errorf("invalid publication extension %q", ext)
		}
		allowed[ext] = true
	}
	return allowed, nil
}

// ValidateWorkspaceDestination checks static destination syntax without I/O.
// PublishWorkspace separately opens and validates the actual parent.
func ValidateWorkspaceDestination(destination string) error {
	if !utf8.ValidString(destination) || strings.ContainsRune(destination, 0) || !filepath.IsAbs(destination) || filepath.Clean(destination) != destination || destination == string(filepath.Separator) || !workspacePathValid(filepath.Base(destination), WorkspaceLimits{MaxPathBytes: 1024, MaxDepth: 1}) {
		return fmt.Errorf("publication destination must be a canonical absolute fresh directory")
	}
	return nil
}

func (p WorkspacePublicationPolicy) Approve(ctx context.Context, r WorkspacePublicationRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m := r.Manifest
	if r.ParentIdentity == "" || r.ManifestSHA256 != workspaceJSONHash(m) || (p.ExpectedProgram != "" && p.ExpectedProgram != m.Program) || (p.ExpectedInputSnapshot != "" && p.ExpectedInputSnapshot != m.InputSnapshot) {
		return fmt.Errorf("workspace publication identity denied")
	}
	if p.Destination != r.Destination || p.MaxFiles < 1 || p.MaxBytes < 1 || p.MaxDirectories < 0 || len(p.Extensions) == 0 || m.TotalFiles > p.MaxFiles || m.TotalBytes > p.MaxBytes || m.TotalDirectories > p.MaxDirectories {
		return fmt.Errorf("workspace publication exceeds policy or destination is not authorized")
	}
	allowed, err := workspaceExtensions(p.Extensions)
	if err != nil {
		return err
	}
	for _, e := range m.Files {
		if e.Kind == "file" && !allowed[strings.ToLower(path.Ext(e.Path))] {
			return fmt.Errorf("publication extension denied for %q", e.Path)
		}
	}
	return nil
}

// validateWorkspaceResult independently checks the sealed artifact and manifest
// rather than trusting a guest-supplied list of paths or hashes.
func validateWorkspaceResult(r *WorkspaceResult) error {
	if r == nil || !r.sealed || r.manifest.Version != workspaceVersion || r.digest == "" || r.manifest.Program == "" || r.manifest.InputSnapshot == "" || r.manifest.Runtime == "" || r.manifest.RunOptions == "" || len(r.nodes) != len(r.manifest.Files) {
		return fmt.Errorf("workspace result is not sealed")
	}
	l, err := workspaceLimits(r.manifest.Limits)
	if err != nil || l != r.manifest.Limits || r.manifest.MaxSteps < 1 || r.manifest.MaxSteps > MaxRunSteps || r.manifest.Steps < 0 || r.manifest.Steps > r.manifest.MaxSteps || r.manifest.Operations < 0 || r.manifest.Operations > l.MaxOperations || r.manifest.CumulativeWriteBytes < 0 || r.manifest.CumulativeWriteBytes > l.MaxWrittenBytes {
		return fmt.Errorf("workspace manifest execution limits mismatch")
	}
	if len(r.nodes) > l.MaxFiles+l.MaxDirectories {
		return fmt.Errorf("workspace node limit exceeded")
	}
	files, dirs, total := 0, 0, 0
	prev := ""
	aliases := map[string]bool{}
	for _, e := range r.manifest.Files {
		if !workspacePathValid(e.Path, l) || e.Path <= prev || aliases[strings.ToLower(e.Path)] {
			return fmt.Errorf("invalid or noncanonical workspace manifest path %q", e.Path)
		}
		prev = e.Path
		aliases[strings.ToLower(e.Path)] = true
		if parent := path.Dir(e.Path); parent != "." {
			n, ok := r.nodes[parent]
			if !ok || !n.dir {
				return fmt.Errorf("invalid manifest parent %q", parent)
			}
		}
		n, ok := r.nodes[e.Path]
		if !ok {
			return fmt.Errorf("missing frozen output %q", e.Path)
		}
		if n.dir {
			if e.Kind != "directory" || e.Bytes != 0 || e.SHA256 != "" || n.text != "" {
				return fmt.Errorf("invalid directory entry %q", e.Path)
			}
			dirs++
		} else {
			if e.Kind != "file" || e.Bytes != len(n.text) || e.Bytes > l.MaxFileBytes || !utf8.ValidString(n.text) || e.SHA256 != workspaceHash(n.text) || e.Bytes > l.MaxBytes-total {
				return fmt.Errorf("invalid frozen file %q", e.Path)
			}
			files++
			total += e.Bytes
		}
	}
	if files != r.manifest.TotalFiles || dirs != r.manifest.TotalDirectories || total != r.manifest.TotalBytes || files > l.MaxFiles || dirs > l.MaxDirectories || total > r.manifest.CumulativeWriteBytes || workspaceJSONHash(r.manifest) != r.digest {
		return fmt.Errorf("workspace manifest identity or totals mismatch")
	}
	return nil
}

// PublishWorkspace validates a sealed result, invokes the runner's approval,
// and atomically exposes a complete fresh directory. destination must be an
// absolute, already canonical path selected by the trusted runner, whose
// parent and ancestors it controls. The runner must serialize changes to the
// parent and ancestor names with publication through the final rename: the
// rename targets the approved directory descriptor, not a newly resolved path.
// The runner must also ensure exclusive publisher control of the staging entry
// and its entire subtree from creation through commit or failure cleanup. In
// particular, host-side maintenance must not move, replace, or modify staging
// entries. The final identity checks detect observed substitutions but cannot
// make checking the source identity and renaming it one atomic operation.
// No staging is created before approval. Host publication is Linux/macOS only.
func PublishWorkspace(ctx context.Context, r *WorkspaceResult, destination string, approve WorkspaceApprover) error {
	if ctx == nil || approve == nil {
		return fmt.Errorf("workspace publication requires explicit runner authorization")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ValidateWorkspaceDestination(destination); err != nil {
		return err
	}
	if err := validateWorkspaceResult(r); err != nil {
		return err
	}
	return publishWorkspaceNative(ctx, r, destination, approve)
}
