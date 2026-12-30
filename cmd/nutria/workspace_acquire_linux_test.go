//go:build nutria_experimental_workspace && linux

package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestWorkspaceCLILinuxPinnedAcquisition(t *testing.T) {
	root := workspaceCLITestDir(t)
	workspaceCLIWrite(t, root, "selected.txt", "original")
	parent, err := openWorkspaceRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(parent)
	pinned, err := unix.Openat(parent, "selected.txt", unix.O_PATH|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(pinned)
	var info unix.Stat_t
	if err := unix.Fstat(pinned, &info); err != nil {
		t.Fatal(err)
	}
	// Replace the original name after pinning with a non-regular object.
	if err := os.Rename(filepath.Join(root, "selected.txt"), filepath.Join(root, "moved.txt")); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(filepath.Join(root, "selected.txt"), 0600); err != nil {
		t.Fatal(err)
	}
	fd, _, err := reopenWorkspacePinnedRegular(pinned, info)
	if err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(fd), "pinned")
	defer f.Close()
	got, err := io.ReadAll(f)
	if err != nil || string(got) != "original" {
		t.Fatalf("reopened substituted name: %q, %v", got, err)
	}
	if _, err := readWorkspaceFile(context.Background(), parent, "selected.txt", 1024); err == nil {
		t.Fatal("accepted FIFO")
	}
	dev, err := openWorkspaceRoot("/dev")
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(dev)
	if fd, _, err := openWorkspaceRegularInput(dev, "null"); err == nil {
		unix.Close(fd)
		t.Fatal("accepted character device")
	}
}
