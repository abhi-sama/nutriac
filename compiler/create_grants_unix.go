//go:build darwin || linux

package compiler

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/nutria-lang/nutriac/token"
	"golang.org/x/sys/unix"
)

const nativeCreateAvailable = true

func (m *machine) createGrantedFile(at token.Pos, name string, parts []string, contents string) error {
	parent, atRoot, err := openGrantedParentWithFlags(m.root, parts[:len(parts)-1], createDirFlags)
	if err != nil {
		if atRoot || errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
			createDenied(at, name, false)
		}
		return err
	}
	defer unix.Close(parent)
	base := parts[len(parts)-1]
	kind, err := grantedFileType(parent, base)
	if err == nil {
		if kind == unix.S_IFLNK {
			createDenied(at, name, false)
		}
		return unix.EEXIST
	}
	if !errors.Is(err, unix.ENOENT) {
		return err
	}
	err = publishNewFile(parent, base, func(f *os.File) error {
		n, err := io.WriteString(f, contents)
		if err == nil && n != len(contents) {
			err = io.ErrShortWrite
		}
		return err
	})
	if errors.Is(err, unix.EEXIST) {
		// The target raced into existence; never follow it, even on retry.
		if kind, err := grantedFileType(parent, base); err == nil && kind == unix.S_IFLNK {
			createDenied(at, name, false)
		}
	}
	return err
}

// Stage in a private directory beneath the already opened destination parent.
// Linkat is an atomic create-if-absent operation; unlike Rename, it cannot
// overwrite. Publish only after the complete write, sync and close succeed.
func publishNewFile(parent int, base string, write func(*os.File) error) error {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	stage := ".nutria-create-" + hex.EncodeToString(random[:])
	// Some filesystems are case-insensitive. The stage must never be the target.
	if strings.EqualFold(stage, base) {
		return unix.EINVAL
	}
	if err := unix.Mkdirat(parent, stage, 0700); err != nil {
		// A collision on an internal staging name is not a destination collision.
		if errors.Is(err, unix.EEXIST) {
			return unix.EIO
		}
		return err
	}
	defer unix.Unlinkat(parent, stage, unix.AT_REMOVEDIR)
	dir, err := unix.Openat(parent, stage, createDirFlags, 0)
	if err != nil {
		return err
	}
	defer unix.Close(dir)
	fd, err := unix.Openat(dir, "file", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(dir, "file", 0)
	f := os.NewFile(uintptr(fd), "file")
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return unix.Linkat(dir, "file", parent, base, 0)
}
