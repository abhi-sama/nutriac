//go:build darwin || linux

package compiler

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nutria-lang/nutriac/token"
	"golang.org/x/sys/unix"
)

const grantedDirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC | unix.O_NOFOLLOW

// openGrantedParent opens each component relative to its already opened
// parent. On failure, atRoot identifies an error at the script directory.
func openGrantedParent(root string, parts []string) (parent int, atRoot bool, err error) {
	return openGrantedParentWithFlags(root, parts, grantedDirFlags)
}

func openGrantedParentWithFlags(root string, parts []string, flags int) (parent int, atRoot bool, err error) {
	parent, err = unix.Open(root, flags, 0)
	if err != nil {
		return -1, true, err
	}
	for _, part := range parts {
		child, err := unix.Openat(parent, part, flags, 0)
		_ = unix.Close(parent)
		if err != nil {
			return -1, false, err
		}
		parent = child
	}
	return parent, false, nil
}

func grantedFileType(parent int, base string) (uint32, error) {
	var entry unix.Stat_t
	err := unix.Fstatat(parent, base, &entry, unix.AT_SYMLINK_NOFOLLOW)
	return uint32(entry.Mode) & unix.S_IFMT, err
}

// CheckReadGrantDirectories reports a grant naming an existing directory.
// Callers validate grant syntax separately. The check only probes paths
// the runtime can reach, and leaves other I/O errors to the actual read.
func CheckReadGrantDirectories(filename string, names []string) *token.Diagnostic {
	if len(names) == 0 {
		return nil
	}
	filename, err := filepath.Abs(filename)
	if err != nil {
		return nil
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(filename))
	if err != nil {
		return nil
	}
	for _, name := range names {
		if !validReadGrant(name) {
			continue
		}
		parts := strings.Split(name, "/")
		parent, _, err := openGrantedParent(root, parts[:len(parts)-1])
		if err != nil {
			continue
		}
		kind, err := grantedFileType(parent, parts[len(parts)-1])
		_ = unix.Close(parent)
		if err == nil && kind == unix.S_IFDIR {
			return &token.Diagnostic{Code: token.InvalidCapabilities,
				Message: "read grants must name exact files. Found directory " + strconv.Quote(name)}
		}
	}
	return nil
}

// Never validate a link by name and then reopen that name without O_NOFOLLOW.
func (m *machine) openGrantedInput(at token.Pos, name string, parts []string, limit int64) io.ReadCloser {
	parent, atRoot, err := openGrantedParent(m.root, parts[:len(parts)-1])
	if err != nil {
		if atRoot {
			readDenied(at, "cannot open the script directory for granted reads")
		}
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
			readDenied(at, "symbolic links and non-directory parent components are not allowed in granted path %q", name)
		}
		failFile("cannot access", name, err)
	}
	defer unix.Close(parent)
	// Don't normally open special files. Still enforce no-follow and
	// validate the descriptor in case the entry changes before open.
	base := parts[len(parts)-1]
	kind, err := grantedFileType(parent, base)
	if err != nil {
		failFile("cannot access", name, err)
	}
	switch kind {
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
