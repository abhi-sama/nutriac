//go:build nutria_experimental_workspace && (linux || darwin)

package compiler

import (
	"context"
	"errors"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func workspacePublishResult(t testing.TB) *WorkspaceResult {
	t.Helper()
	r, err := workspaceRunTest(t, workspaceTestImports+`fun Main(){need(workspace.TryMkdir("a")); need(workspace.TryMkdir("a/b")); need(workspace.TryCreate("a/b/index.html","hi")); need(workspace.TryMkdir("empty"))}`, WorkspaceLimits{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func canonicalTemp(t testing.TB) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func allowPublication(context.Context, WorkspacePublicationRequest) error { return nil }
func TestWorkspacePublicationAuthorization(t *testing.T) {
	r := workspacePublishResult(t)
	parent := canonicalTemp(t)
	target := filepath.Join(parent, "dist")
	mustEmpty := func() {
		t.Helper()
		entries, err := os.ReadDir(parent)
		if err != nil || len(entries) != 0 {
			t.Fatalf("created without approval: %v %v", entries, err)
		}
	}
	if err := PublishWorkspace(context.Background(), r, target, nil); err == nil {
		t.Fatal("published without authorization")
	}
	mustEmpty()
	deny := func(_ context.Context, req WorkspacePublicationRequest) error {
		mustEmpty()
		if req.ManifestSHA256 == "" || req.ParentIdentity == "" || req.Destination != target {
			t.Fatal(req)
		}
		return errors.New("denied")
	}
	if err := PublishWorkspace(context.Background(), r, target, deny); err == nil {
		t.Fatal("ignore denial")
	}
	mustEmpty()
	policy := WorkspacePublicationPolicy{Destination: target, MaxFiles: 1, MaxBytes: 2, MaxDirectories: 3, Extensions: []string{".xml"}}
	if err := PublishWorkspace(context.Background(), r, target, policy.Approve); err == nil {
		t.Fatal("ignore extension denial")
	}
	mustEmpty()
	policy.Extensions = []string{".html"}
	if err := PublishWorkspace(context.Background(), r, target, func(ctx context.Context, req WorkspacePublicationRequest) error {
		mustEmpty()
		if err := policy.Approve(ctx, req); err != nil {
			return err
		}
		req.Manifest.Files[0].Path = "tamper"
		req.Destination = filepath.Join(parent, "other")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(target, "a/b/index.html"))
	if err != nil || string(got) != "hi" {
		t.Fatal(string(got), err)
	}
	if _, err := os.Stat(filepath.Join(target, "empty")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(parent, "other")); !os.IsNotExist(err) {
		t.Fatal("published to mutated request", err)
	}
	if err := PublishWorkspace(context.Background(), r, target, allowPublication); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	got, err = os.ReadFile(filepath.Join(target, "a/b/index.html"))
	if err != nil || string(got) != "hi" {
		t.Fatal(string(got), err)
	}
}
func TestWorkspacePublisherTamperAndFailureCleanup(t *testing.T) {
	r := workspacePublishResult(t)
	parent := canonicalTemp(t)
	target := filepath.Join(parent, "dist")
	if err := PublishWorkspace(context.Background(), r, target, func(_ context.Context, req WorkspacePublicationRequest) error {
		r.nodes["a/b/index.html"] = workspaceNode{text: "different"}
		return nil
	}); err == nil {
		t.Fatal("changed content accepted")
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	r = workspacePublishResult(t)
	fd, identity, err := workspacePublicationParent(target)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	injected := errors.New("injected short write")
	if err := stageAndPublishWorkspace(context.Background(), r, fd, "dist", target, identity, func(ctx context.Context, f *os.File, s string) error {
		_, _ = io.WriteString(f, "partial")
		return injected
	}); !errors.Is(err, injected) {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatal("left staging after failed write", entries, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := PublishWorkspace(ctx, r, target, func(context.Context, WorkspacePublicationRequest) error { cancel(); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}
func TestWorkspacePublisherRaceAndSymlink(t *testing.T) {
	r := workspacePublishResult(t)
	parent := canonicalTemp(t)
	target := filepath.Join(parent, "dist")
	outside := canonicalTemp(t)
	if err := os.Symlink(outside, filepath.Join(parent, "link")); err != nil {
		t.Fatal(err)
	}
	if err := PublishWorkspace(context.Background(), r, filepath.Join(parent, "link", "dist"), allowPublication); err == nil {
		t.Fatal("symlink parent followed")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	ready := make(chan struct{}, 2)
	goOn := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- PublishWorkspace(context.Background(), r, target, func(context.Context, WorkspacePublicationRequest) error { ready <- struct{}{}; <-goOn; return nil })
		}()
	}
	for i := 0; i < 2; i++ {
		select {
		case <-ready:
		case err := <-errs:
			close(goOn)
			wg.Wait()
			t.Fatal(err)
		}
	}
	close(goOn)
	wg.Wait()
	close(errs)
	wins, losses := 0, 0
	for err := range errs {
		if err == nil {
			wins++
		} else if errors.Is(err, os.ErrExist) {
			losses++
		} else {
			t.Fatal(err)
		}
	}
	if wins != 1 || losses != 1 {
		t.Fatalf("wins %d losses %d", wins, losses)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 2 {
		t.Fatal("staging leaked", entries, err)
	}
}

func TestWorkspaceStageIdentityReplacement(t *testing.T) {
	r := workspacePublishResult(t)
	parent := canonicalTemp(t)
	outside := canonicalTemp(t)
	target := filepath.Join(parent, "dist")
	fd, identity, err := workspacePublicationParent(target)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	changed := false
	err = stageAndPublishWorkspace(context.Background(), r, fd, "dist", target, identity, func(ctx context.Context, f *os.File, s string) error {
		if !changed {
			changed = true
			entries, e := os.ReadDir(parent)
			if e != nil || len(entries) != 1 {
				t.Fatalf("stage entries %v %v", entries, e)
			}
			name := filepath.Join(parent, entries[0].Name())
			if e = os.Rename(name, filepath.Join(parent, "moved")); e != nil {
				t.Fatal(e)
			}
			if e = os.Symlink(outside, name); e != nil {
				t.Fatal(e)
			}
		}
		return writeWorkspaceFile(ctx, f, s)
	})
	if err == nil || !changed {
		t.Fatal("replaced stage published", err)
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("unexpected target", err)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if entries, err := os.ReadDir(filepath.Join(parent, "moved")); err != nil || len(entries) != 0 {
		t.Fatal("private contents not cleaned via descriptor", entries, err)
	}
}

// Arm after the staged file is complete. The first final Err check succeeds;
// the next check observes cancellation, modeling expiry during identity checks.
type workspaceFinalCommitContext struct {
	context.Context
	cancel context.CancelFunc
	armed  bool
	checks int
}

func (c *workspaceFinalCommitContext) Err() error {
	if c.armed {
		c.checks++
		if c.checks == 2 {
			c.cancel()
		}
	}
	return c.Context.Err()
}
func TestWorkspacePublisherFinalCancellation(t *testing.T) {
	r, err := workspaceRunTest(t, workspaceTestImports+`fun Main(){need(workspace.TryCreate("out.txt","ok"))}`, WorkspaceLimits{})
	if err != nil {
		t.Fatal(err)
	}
	parent := canonicalTemp(t)
	target := filepath.Join(parent, "dist")
	fd, identity, err := workspacePublicationParent(target)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &workspaceFinalCommitContext{Context: base, cancel: cancel}
	err = stageAndPublishWorkspace(ctx, r, fd, "dist", target, identity, func(_ context.Context, f *os.File, s string) error {
		if err := writeWorkspaceFile(context.Background(), f, s); err != nil {
			return err
		}
		ctx.armed = true
		return nil
	})
	if !errors.Is(err, context.Canceled) || ctx.checks != 2 {
		t.Fatalf("final checkpoint not observed: checks %d err %v", ctx.checks, err)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatalf("publication or staging survived cancellation: %v %v", entries, err)
	}
}
