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
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Mode&0022 != 0 || (stat.Uid != uint32(os.Geteuid()) && stat.Uid != 0) {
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
