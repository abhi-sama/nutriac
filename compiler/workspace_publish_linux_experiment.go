//go:build nutria_experimental_workspace && linux

package compiler

import "golang.org/x/sys/unix"

func workspaceRenameExclusive(from int, source string, to int, destination string) error {
	return unix.Renameat2(from, source, to, destination, unix.RENAME_NOREPLACE)
}
