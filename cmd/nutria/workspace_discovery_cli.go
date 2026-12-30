//go:build nutria_experimental_workspace && (darwin || linux)

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/compiler"
	"golang.org/x/sys/unix"
)

const maxWorkspaceDirectoryScan = 4096

type workspaceDiscoveryRule struct {
	directory, pattern string
	read               bool
}

func validDiscoveryPath(name string) bool {
	return utf8.ValidString(name) && len(name) <= 1024 && strings.Count(name, "/") < 16 && compiler.ValidateReadGrants([]string{name}) == nil
}

func parseWorkspaceDiscovery(data json.RawMessage) ([]workspaceDiscoveryRule, error) {
	var items []json.RawMessage
	if err := policyArray(data, "discover", &items); err != nil {
		return nil, err
	}
	if len(items) > compiler.MaxWorkspaceListingDirectories {
		return nil, fmt.Errorf("too many workspace discovery directories")
	}
	out := make([]workspaceDiscoveryRule, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		var r workspaceDiscoveryRule
		if err := policyObject(item, "discovery rule", func(key string, raw json.RawMessage) error {
			var err error
			switch key {
			case "directory":
				r.directory, err = workspaceString(raw, key)
			case "pattern":
				r.pattern, err = workspaceString(raw, key)
			case "read":
				switch string(raw) {
				case "true":
					r.read = true
				case "false":
					r.read = false
				default:
					return fmt.Errorf("discovery read must be a Boolean")
				}
			default:
				return unknownPolicyField("discovery rule", key)
			}
			return err
		}); err != nil {
			return nil, err
		}
		if !validDiscoveryPath(r.directory) || seen[r.directory] || r.pattern == "" || len(r.pattern) > 128 || strings.ContainsAny(r.pattern, "/\\:\x00") {
			return nil, fmt.Errorf("discovery requires a unique relative directory and a bounded basename pattern")
		}
		if _, err := path.Match(r.pattern, ""); err != nil {
			return nil, fmt.Errorf("invalid discovery pattern: %w", err)
		}
		seen[r.directory] = true
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].directory < out[j].directory })
	return out, nil
}

func validateWorkspaceDiscoveryPins(p workspaceCLIInput) error {
	if (p.expectedListings != nil && len(p.expectedListings) != len(p.discovery)) || (p.expected != nil && len(p.discovery) > 0 && p.expectedListings == nil) {
		return fmt.Errorf("expected_listing_sha256 must cover every selected listing when pinning files")
	}
	if p.expectedListings != nil {
		for _, r := range p.discovery {
			if !workspaceDigest(p.expectedListings[r.directory]) {
				return fmt.Errorf("missing expected listing digest for %q", r.directory)
			}
		}
	}
	return nil
}

// Open only the selected directory, descriptor-relatively. Listing occurs in
// the trusted runner before the guest executes; it is never a native guest
// filesystem capability.
func openWorkspaceDiscoveryDirectory(root int, name string) (int, error) {
	if !validDiscoveryPath(name) {
		return -1, fmt.Errorf("invalid discovery directory")
	}
	parent, err := unix.Openat(root, ".", workspaceDirFlags, 0)
	if err != nil {
		return -1, err
	}
	for _, part := range strings.Split(name, "/") {
		if err := validateWorkspaceAcquisitionDirectory(parent); err != nil {
			unix.Close(parent)
			return -1, err
		}
		child, err := unix.Openat(parent, part, workspaceDirFlags, 0)
		unix.Close(parent)
		if err != nil {
			return -1, err
		}
		parent = child
	}
	if err := validateWorkspaceAcquisitionDirectory(parent); err != nil {
		unix.Close(parent)
		return -1, err
	}
	return parent, nil
}

func collectWorkspaceListing(ctx context.Context, root int, r workspaceDiscoveryRule, scanned *int, remaining int) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fd, err := openWorkspaceDiscoveryDirectory(root, r.directory)
	if err != nil {
		return nil, fmt.Errorf("discover %q: %w", r.directory, err)
	}
	dir := os.NewFile(uintptr(fd), r.directory)
	defer dir.Close()
	var before, after unix.Stat_t
	if err := unix.Fstat(fd, &before); err != nil {
		return nil, err
	}
	names := make([]string, 0)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Read names only (no DirEntry.Info or implicit metadata lookup).
		// Count *all* examined entries, including nonmatches. Request one
		// extra bounded entry to distinguish exact limit from truncation.
		n := min(64, maxWorkspaceDirectoryScan-*scanned+1)
		entries, err := dir.Readdirnames(n)
		if err != nil && err != io.EOF {
			return nil, err
		}
		*scanned += len(entries)
		if *scanned > maxWorkspaceDirectoryScan {
			return nil, fmt.Errorf("workspace discovery scan limit exceeded")
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			match, e := path.Match(r.pattern, entry)
			if e != nil {
				return nil, e
			}
			if !match {
				continue
			}
			name := r.directory + "/" + entry
			if !validDiscoveryPath(name) || len(names) >= remaining {
				return nil, fmt.Errorf("workspace discovery name or result limit exceeded")
			}
			// Never follow links or trust ambient Info/open. Reject all selected
			// non-regular entries, even for names-only authority.
			var info unix.Stat_t
			if err := unix.Fstatat(fd, entry, &info, unix.AT_SYMLINK_NOFOLLOW); err != nil {
				return nil, fmt.Errorf("discover %q: %w", name, err)
			}
			if info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1 {
				return nil, fmt.Errorf("discovery selected a non-regular or hard-linked file: %q", name)
			}
			names = append(names, name)
		}
		if err == io.EOF {
			break
		}
	}
	if err := unix.Fstat(fd, &after); err != nil || before.Dev != after.Dev || before.Ino != after.Ino || before.Mtim != after.Mtim || before.Ctim != after.Ctim {
		return nil, fmt.Errorf("workspace directory changed during discovery: %q", r.directory)
	}
	sort.Strings(names)
	for i := 1; i < len(names); i++ {
		if names[i] == names[i-1] {
			return nil, fmt.Errorf("duplicate discovery name %q", names[i])
		}
	}
	return names, nil
}

func expandWorkspaceDiscovery(ctx context.Context, root int, p workspaceCLIInput) (map[string][]string, []string, error) {
	if len(p.discovery) == 0 {
		return nil, p.inputs, nil
	}
	if err := validateWorkspaceDiscoveryPins(p); err != nil {
		return nil, nil, err
	}
	listings := make(map[string][]string, len(p.discovery))
	inputs := append([]string(nil), p.inputs...)
	sourceSet, dataSet := map[string]bool{}, map[string]bool{}
	for _, name := range p.sources {
		sourceSet[name] = true
	}
	for _, name := range inputs {
		dataSet[name] = true
	}
	scanned, remaining := 0, compiler.MaxWorkspaceListingEntries
	for _, rule := range p.discovery {
		names, err := collectWorkspaceListing(ctx, root, rule, &scanned, remaining)
		if err != nil {
			return nil, nil, err
		}
		remaining -= len(names)
		if p.expectedListings != nil {
			raw, err := json.Marshal(names)
			if err != nil {
				return nil, nil, err
			}
			if fmt.Sprintf("%x", sha256.Sum256(raw)) != p.expectedListings[rule.directory] {
				return nil, nil, fmt.Errorf("workspace listing digest mismatch for %q", rule.directory)
			}
		}
		listings[rule.directory] = names
		if rule.read {
			for _, name := range names {
				if sourceSet[name] {
					return nil, nil, fmt.Errorf("discovery read conflicts with source %q", name)
				}
				if !dataSet[name] {
					if len(inputs)+len(p.sources) >= 512 {
						return nil, nil, fmt.Errorf("workspace input file limit exceeded")
					}
					inputs = append(inputs, name)
					dataSet[name] = true
				}
			}
		}
	}
	if p.expected != nil {
		if len(p.expected) != len(p.sources)+len(inputs) {
			return nil, nil, fmt.Errorf("expected digests must cover all discovered and exact files")
		}
		for _, name := range inputs {
			if !workspaceDigest(p.expected[name]) {
				return nil, nil, fmt.Errorf("missing expected digest for %q", name)
			}
		}
	}
	sort.Strings(inputs)
	return listings, inputs, nil
}
