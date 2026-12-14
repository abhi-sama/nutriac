//go:build darwin || linux

package compiler

import (
	"errors"
	"io"
	"os"

	"github.com/nutria-lang/nutriac/token"
	"golang.org/x/sys/unix"
)

// Open each component relative to the directory descriptor already opened.
// Never validate a link by name and then reopen that name without O_NOFOLLOW.
func (m *machine) openGrantedInput(at token.Pos, name string, parts []string, limit int64) io.ReadCloser {
	const dirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC | unix.O_NOFOLLOW
	parent, err := unix.Open(m.root, dirFlags, 0)
	if err != nil {
		readDenied(at, "cannot open the script directory for granted reads")
	}
	defer func() { _ = unix.Close(parent) }()
	for _, part := range parts[:len(parts)-1] {
		child, err := unix.Openat(parent, part, dirFlags, 0)
		if err != nil {
			if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
				readDenied(at, "symbolic links and non-directory parent components are not allowed in granted path %q", name)
			}
			failFile("cannot access", name, err)
		}
		_ = unix.Close(parent)
		parent = child
	}
	// Don't normally open special files. Still enforce no-follow and
	// validate the descriptor in case the entry changes before open.
	base := parts[len(parts)-1]
	var entry unix.Stat_t
	if err := unix.Fstatat(parent, base, &entry, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		failFile("cannot access", name, err)
	}
	switch entry.Mode & unix.S_IFMT {
	case unix.S_IFLNK:
		readDenied(at, "symbolic links are not allowed in granted path %q", name)
	case unix.S_IFREG:
	default:
		failInput("io_error", "expected a regular file: %q", name)
	}
	fd, err := unix.Openat(parent, base, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) {
			readDenied(at, "symbolic links are not allowed in granted path %q", name)
		}
		failFile("cannot open", name, err)
	}
	f := os.NewFile(uintptr(fd), base)
	owned := true
	defer func() {
		if owned {
			_ = f.Close()
		}
	}()
	info, err := f.Stat()
	if err != nil {
		failFile("cannot inspect", name, err)
	}
	if !info.Mode().IsRegular() {
		failInput("io_error", "expected a regular file: %q", name)
	}
	if limit > 0 && info.Size() > limit {
		m.fail(at, "file exceeds %d byte limit: %s", limit, base)
	}
	owned = false
	return f
}
