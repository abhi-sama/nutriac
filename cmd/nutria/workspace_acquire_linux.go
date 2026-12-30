//go:build nutria_experimental_workspace && linux

package main

import (
	"fmt"
	"strconv"

	"golang.org/x/sys/unix"
)

const workspaceRequiresTrustedAcquisition = false

func validateWorkspaceAcquisitionDirectory(_ int) error { return nil }
func validateWorkspaceAcquisitionAncestor(_ int) error  { return nil }

// O_PATH pins a name without invoking a device's open handler. Validate that
// object first, then reopen that exact inode via kernel procfs, not the name.
func openWorkspaceRegularInput(parent int, base string) (int, unix.Stat_t, error) {
	var info unix.Stat_t
	pinned, err := unix.Openat(parent, base, unix.O_PATH|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return -1, info, err
	}
	defer unix.Close(pinned)
	if err := unix.Fstat(pinned, &info); err != nil {
		return -1, info, err
	}
	if info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1 {
		return -1, info, fmt.Errorf("expected a regular, non-hard-linked file")
	}
	return reopenWorkspacePinnedRegular(pinned, info)
}

// The proc descriptor directory must be real procfs. A missing procfs fails
// closed; there is no fallback to reopening a potentially replaced filename.
func reopenWorkspacePinnedRegular(pinned int, info unix.Stat_t) (int, unix.Stat_t, error) {
	proc, err := unix.Open("/proc/self/fd", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, info, fmt.Errorf("workspace acquisition requires kernel procfs: %w", err)
	}
	defer unix.Close(proc)
	var fs unix.Statfs_t
	if err := unix.Fstatfs(proc, &fs); err != nil || fs.Type != unix.PROC_SUPER_MAGIC {
		return -1, info, fmt.Errorf("workspace acquisition requires kernel procfs")
	}
	fd, err := unix.Openat(proc, strconv.Itoa(pinned), unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	return fd, info, err
}
