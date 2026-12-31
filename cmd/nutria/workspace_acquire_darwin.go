//go:build nutria_experimental_workspace && darwin

package main

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

const workspaceRequiresTrustedAcquisition = true

// Darwin has no Linux O_PATH/procfd equivalent. A runner must explicitly
// assert exclusive control of the acquisition namespace. Reject observed
// directories writable by other POSIX users; ACLs and other same-privilege
// processes remain the trusted runner's responsibility.
func validateWorkspaceAcquisitionDirectory(fd int) error {
	return validateWorkspaceDarwinDirectory(fd, false)
}

// Shared sticky ancestors such as /private/tmp are valid only when owned by
// root or the runner; each next opened descriptor is checked immediately
// before it is used. The selected root and descendants never get this
// exception. As before, ACLs and same-privilege writers require runner trust.
func validateWorkspaceAcquisitionAncestor(fd int) error {
	return validateWorkspaceDarwinDirectory(fd, true)
}
func validateWorkspaceDarwinDirectory(fd int, ancestor bool) error {
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	trustedOwner := stat.Uid == uint32(os.Geteuid()) || stat.Uid == 0
	writable := stat.Mode&0022 != 0
	stickyAncestor := ancestor && stat.Mode&unix.S_ISVTX != 0
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || !trustedOwner || (writable && !stickyAncestor) {
		if ancestor {
			return fmt.Errorf("macOS acquisition ancestor must be owned by the runner or root and not group/world writable unless sticky")
		}
		return fmt.Errorf("macOS acquisition directory must be owned by the runner or root and not group/world writable")
	}
	return nil
}

func openWorkspaceRegularInput(parent int, base string) (int, unix.Stat_t, error) {
	var info unix.Stat_t
	if err := validateWorkspaceAcquisitionDirectory(parent); err != nil {
		return -1, info, err
	}
	if err := unix.Fstatat(parent, base, &info, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return -1, info, err
	}
	if info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1 {
		return -1, info, fmt.Errorf("expected a regular, non-hard-linked file")
	}
	fd, err := unix.Openat(parent, base, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	return fd, info, err
}
