//go:build nutria_experimental_workspace && darwin

package compiler

import "golang.org/x/sys/unix"

func workspaceRenameExclusive(from int, source string, to int, destination string) error {
	return unix.RenameatxNp(from, source, to, destination, unix.RENAME_EXCL)
}
