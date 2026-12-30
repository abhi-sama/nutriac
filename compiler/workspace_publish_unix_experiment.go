//go:build nutria_experimental_workspace && (darwin || linux)

package compiler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func workspacePublicationParent(destination string) (int, string, error) {
	dir := filepath.Dir(destination)
	var parts []string
	if dir != "/" {
		parts = strings.Split(strings.TrimPrefix(dir, "/"), "/")
	}
	fd, _, err := openGrantedParentWithFlags("/", parts, createDirFlags)
	if err != nil {
		return -1, "", err
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		unix.Close(fd)
		return -1, "", err
	}
	return fd, fmt.Sprintf("%d:%d", stat.Dev, stat.Ino), nil
}
func workspaceParentUnchanged(destination, identity string) error {
	fd, actual, err := workspacePublicationParent(destination)
	if err != nil {
		return err
	}
	unix.Close(fd)
	if actual != identity {
		return fmt.Errorf("publication parent identity changed")
	}
	return nil
}
func stageParent(root int, name string) (int, error) {
	parent, err := unix.Openat(root, ".", createDirFlags, 0)
	if err != nil {
		return -1, err
	}
	dir := path.Dir(name)
	if dir == "." {
		return parent, nil
	}
	for _, part := range strings.Split(dir, "/") {
		child, err := unix.Openat(parent, part, createDirFlags, 0)
		unix.Close(parent)
		if err != nil {
			return -1, err
		}
		parent = child
	}
	return parent, nil
}
func publishWorkspaceNative(ctx context.Context, r *WorkspaceResult, destination string, approve WorkspaceApprover) error {
	parent, identity, err := workspacePublicationParent(destination)
	if err != nil {
		return err
	}
	defer unix.Close(parent)
	base := filepath.Base(destination)
	if _, err := grantedFileType(parent, base); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, unix.ENOENT) {
		return err
	}
	manifest, digest := r.Manifest()
	request := WorkspacePublicationRequest{Manifest: manifest, ManifestSHA256: digest, Destination: destination, ParentIdentity: identity}
	if err := approve(ctx, request); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.digest != digest {
		return fmt.Errorf("sealed manifest identity changed during approval")
	}
	if err := validateWorkspaceResult(r); err != nil {
		return err
	}
	if err := workspaceParentUnchanged(destination, identity); err != nil {
		return err
	}
	return stageAndPublishWorkspace(ctx, r, parent, base, destination, identity, writeWorkspaceFile)
}

func stageIdentityMatches(parent int, stage string, fd int) bool {
	var opened, named unix.Stat_t
	return unix.Fstat(fd, &opened) == nil && unix.Fstatat(parent, stage, &named, unix.AT_SYMLINK_NOFOLLOW) == nil && uint32(named.Mode)&unix.S_IFMT == unix.S_IFDIR && opened.Dev == named.Dev && opened.Ino == named.Ino
}

func stageAndPublishWorkspace(ctx context.Context, r *WorkspaceResult, parent int, base, destination, identity string, write func(context.Context, *os.File, string) error) (err error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	stage := ".nutria-workspace-" + hex.EncodeToString(random[:])
	if strings.EqualFold(stage, base) {
		return fmt.Errorf("internal staging name conflicts with destination")
	}
	if err := unix.Mkdirat(parent, stage, 0700); err != nil {
		return err
	}
	published := false
	stageChanged := false
	defer func() {
		if !published && !stageChanged {
			if cleanup := unix.Unlinkat(parent, stage, unix.AT_REMOVEDIR); cleanup != nil {
				err = errors.Join(err, fmt.Errorf("could not remove private staging directory: %w", cleanup))
			}
		}
	}()
	root, err := unix.Openat(parent, stage, createDirFlags, 0)
	if err != nil {
		return err
	}
	defer unix.Close(root)
	defer func() {
		if !published && !stageIdentityMatches(parent, stage, root) {
			stageChanged = true
			err = errors.Join(err, fmt.Errorf("private staging name was replaced; refusing to unlink unknown entry"))
		}
	}()
	created := make([]WorkspaceOutputEntry, 0, len(r.manifest.Files))
	defer func() {
		if published {
			return
		}
		for i := len(created) - 1; i >= 0; i-- {
			e := created[i]
			fd, err := stageParent(root, e.Path)
			if err != nil {
				continue
			}
			flags := 0
			if e.Kind == "directory" {
				flags = unix.AT_REMOVEDIR
			}
			_ = unix.Unlinkat(fd, path.Base(e.Path), flags)
			unix.Close(fd)
		}
	}()
	for _, e := range r.manifest.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		fd, err := stageParent(root, e.Path)
		if err != nil {
			return err
		}
		name := path.Base(e.Path)
		if e.Kind == "directory" {
			err = unix.Mkdirat(fd, name, 0700)
			if err == nil {
				created = append(created, e)
			}
			unix.Close(fd)
			if err != nil {
				return err
			}
			continue
		}
		f, err := unix.Openat(fd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
		unix.Close(fd)
		if err != nil {
			return err
		}
		created = append(created, e)
		file := os.NewFile(uintptr(f), name)
		text := r.nodes[e.Path].text
		err = write(ctx, file, text)
		closeErr := file.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := workspaceParentUnchanged(destination, identity); err != nil {
		return err
	}
	if !stageIdentityMatches(parent, stage, root) {
		return fmt.Errorf("private staging directory identity changed")
	}
	// Source identity check and name-based rename are not atomic together.
	// PublishWorkspace requires exclusive staging control through commit/cleanup.
	// No fallback to overwrite or non-atomic rename on unsupported filesystems.
	// Observe cancellation that arrived during the identity checks. Cancellation
	// racing the atomic syscall cannot undo a successful commit.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := workspaceRenameExclusive(parent, stage, parent, base); err != nil {
		return err
	}
	published = true
	// Once rename succeeded, report success even if cancellation arrives later.
	return nil
}
func writeWorkspaceFile(ctx context.Context, f *os.File, text string) error {
	for len(text) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunk := text
		if len(chunk) > 64<<10 {
			chunk = chunk[:64<<10]
		}
		n, err := io.WriteString(f, chunk)
		if err != nil {
			return err
		}
		if n != len(chunk) {
			return io.ErrShortWrite
		}
		text = text[n:]
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return f.Sync()
}
