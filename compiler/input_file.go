package compiler

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/nutria-lang/nutriac/token"
)

// openInputFile transfers ownership to the caller on success. A zero size
// limit leaves byte accounting to a streaming reader.
func (m *machine) openInputFile(at token.Pos, path string, sizeLimit int64) io.ReadCloser {
	if m.embedded != nil {
		return m.openEmbeddedFile(at, path, sizeLimit)
	}
	parts := m.relativeParts(path, at)
	if m.readGrants != nil {
		m.requireReadGrant(at, path)
		return m.openGrantedInput(at, path, parts, sizeLimit)
	}
	resolved := m.root
	for _, part := range parts {
		resolved = filepath.Join(resolved, part)
		info, err := os.Lstat(resolved)
		if err != nil {
			failFile("cannot access", path, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			next, err := filepath.EvalSymlinks(resolved)
			if err != nil {
				// A dangling/unresolvable symlink has no verified in-root
				// destination, unlike a missing ordinary path component.
				m.fail(at, "cannot verify symbolic link stays inside the program directory: %q", path)
			}
			m.requireInside(m.root, next, path, at)
			resolved = next
		}
	}

	// Check before opening as well, so ordinary special files are not opened.
	info, err := os.Stat(resolved)
	if err != nil {
		failFile("cannot access", path, err)
	}
	if !info.Mode().IsRegular() {
		failInput("io_error", "expected a regular file: %q", path)
	}
	if sizeLimit > 0 && info.Size() > sizeLimit {
		m.fail(at, "file exceeds %d byte limit: %s", sizeLimit, filepath.Base(path))
	}
	f, err := os.Open(resolved)
	if err != nil {
		failFile("cannot open", path, err)
	}
	owned := true
	defer func() {
		if owned {
			f.Close()
		}
	}()
	info, err = f.Stat()
	if err != nil {
		failFile("cannot inspect", path, err)
	}
	if !info.Mode().IsRegular() {
		failInput("io_error", "expected a regular file: %q", path)
	}
	owned = false
	return f
}

func failFile(operation, path string, err error) {
	if errors.Is(err, fs.ErrNotExist) {
		failInput("not_found", "file not found: %q", path)
	}
	if errors.Is(err, fs.ErrPermission) {
		failInput("io_error", "%s file %q: permission denied", operation, path)
	}
	failInput("io_error", "%s file %q", operation, path)
}

func (m *machine) readInputFile(at token.Pos, path string) []byte {
	f := m.openInputFile(at, path, sourceLimit)
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, sourceLimit+1))
	if err != nil {
		failFile("cannot read", path, err)
	}
	if len(data) > sourceLimit {
		m.fail(at, "file exceeds %d byte limit: %s", sourceLimit, filepath.Base(path))
	}
	return data
}
