package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFixture(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}
func requireText(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("%s: got %q %v, want %q", path, data, err, want)
	}
}
func requireNoStages(t *testing.T, root string) {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(root, ".gennativedocs-*"))
	if err != nil || len(found) != 0 {
		t.Fatalf("unwanted stage files %v %v", found, err)
	}
}
func TestPublicationStagesBeforeWriting(t *testing.T) {
	root := t.TempDir()
	a, b, c := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "c")
	writeFixture(t, a, "old a")
	writeFixture(t, c, "old c")
	if err := os.Mkdir(b, 0755); err != nil {
		t.Fatal(err)
	}
	err := publishOutputs([]generatedOutput{{a, []byte("new a")}, {b, []byte("new b")}, {c, []byte("new c")}}, false, os.Rename)
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatal(err)
	}
	requireText(t, a, "old a")
	requireText(t, c, "old c")
	requireNoStages(t, root)
}
func TestPublicationRollsBack(t *testing.T) {
	for _, existing := range []bool{true, false} {
		t.Run(map[bool]string{true: "existing", false: "new"}[existing], func(t *testing.T) {
			root := t.TempDir()
			a, b, c := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "c")
			if existing {
				writeFixture(t, a, "old a")
			}
			writeFixture(t, b, "old b")
			writeFixture(t, c, "old c")
			rename := func(from, to string) error {
				if to == c {
					return errors.New("injected final rename failure")
				}
				return os.Rename(from, to)
			}
			err := publishOutputs([]generatedOutput{{a, []byte("new a")}, {b, []byte("new b")}, {c, []byte("new c")}}, false, rename)
			if err == nil || !strings.Contains(err.Error(), "injected final") {
				t.Fatal(err)
			}
			if existing {
				requireText(t, a, "old a")
			} else if _, err := os.Stat(a); !os.IsNotExist(err) {
				t.Fatal("new destination retained")
			}
			requireText(t, b, "old b")
			requireText(t, c, "old c")
			requireNoStages(t, root)
		})
	}
}
func TestPublicationPreservesModeAndCheckIsReadOnly(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a")
	writeFixture(t, path, "old")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	outputs := []generatedOutput{{path, []byte("new")}}
	if err := publishOutputs(outputs, true, os.Rename); err == nil {
		t.Fatal("stale check succeeded")
	}
	requireText(t, path, "old")
	if err := publishOutputs(outputs, false, os.Rename); err != nil {
		t.Fatal(err)
	}
	requireText(t, path, "new")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != before.Mode().Perm() {
		t.Fatalf("wrong output mode: %v %v", info, err)
	}
	if err := publishOutputs(outputs, true, os.Rename); err != nil {
		t.Fatal(err)
	}
	requireNoStages(t, root)
}
func TestPublicationLeavesBackupIfRollbackFails(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	writeFixture(t, a, "old a")
	writeFixture(t, b, "old b")
	calls := 0
	rename := func(from, to string) error {
		calls++
		if calls > 1 {
			return errors.New("injected publication/rollback failure")
		}
		return os.Rename(from, to)
	}
	err := publishOutputs([]generatedOutput{{a, []byte("new a")}, {b, []byte("new b")}}, false, rename)
	if err == nil || !strings.Contains(err.Error(), "restore") {
		t.Fatal(err)
	}
	backed, err := filepath.Glob(filepath.Join(root, ".gennativedocs-*"))
	if err != nil || len(backed) != 1 {
		t.Fatalf("expected recovery file, got %v %v", backed, err)
	}
	requireText(t, backed[0], "old a")
	requireText(t, b, "old b")
}

func TestCheckModeRejectsNonRegularDestinations(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "directory")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := publishOutputs([]generatedOutput{{dir, []byte("test")}}, true, os.Rename); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target")
	writeFixture(t, target, "test")
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err == nil {
		if err := publishOutputs([]generatedOutput{{link, []byte("test")}}, true, os.Rename); err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatal(err)
		}
	}
}
func TestCheckModeDoesNotBlockOnFIFO(t *testing.T) {
	mkfifo, err := exec.LookPath("mkfifo")
	if err != nil {
		t.Skip("POSIX mkfifo unavailable")
	}
	raw, err := os.ReadFile("../../../compiler/native_docs.json")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "compiler")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "native_docs.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(mkfifo, filepath.Join(dir, "doc_native_generated.go")).CombinedOutput(); err != nil {
		t.Fatalf("mkfifo: %v %s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGeneratorChild$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "NUTRIA_GENERATOR_TEST_CHILD=check")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatal("check blocked on FIFO")
	}
	if err == nil || !strings.Contains(string(out), "not a regular file") {
		t.Fatalf("%v %s", err, out)
	}
}
