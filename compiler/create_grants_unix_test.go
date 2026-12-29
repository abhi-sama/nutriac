//go:build darwin || linux

package compiler

import (
	"errors"
	"github.com/nutria-lang/nutriac/token"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

func TestPublishNewFileFailureLeavesNoTarget(t *testing.T) {
	root := t.TempDir()
	parent, _, err := openGrantedParent(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(parent)
	failure := errors.New("simulated failure after partial write")
	err = publishNewFile(parent, "out", func(f *os.File) error {
		if _, err := io.WriteString(f, "partial"); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("left entries %v: %v", entries, err)
	}
}

func TestPublishNewFileConcurrentNoOverwrite(t *testing.T) {
	root := t.TempDir()
	parent, _, err := openGrantedParent(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(parent)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	ready := make(chan struct{}, 2)
	goOn := make(chan struct{})
	for _, contents := range []string{"first", "second"} {
		wg.Add(1)
		go func(contents string) {
			defer wg.Done()
			results <- publishNewFile(parent, "out", func(f *os.File) error {
				_, err := io.WriteString(f, contents)
				ready <- struct{}{}
				<-goOn
				return err
			})
		}(contents)
	}
	// Both contenders stage their complete payload before either publishes.
	for i := 0; i < 2; i++ {
		select {
		case <-ready:
		case err := <-results:
			close(goOn)
			wg.Wait()
			t.Fatalf("stage failed: %v", err)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, "out")); !os.IsNotExist(err) {
		close(goOn)
		wg.Wait()
		t.Fatalf("target visible before publish: %v", err)
	}
	close(goOn)
	wg.Wait()
	close(results)
	successes, collisions := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, unix.EEXIST) {
			collisions++
		} else {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(filepath.Join(root, "out"))
	entries, listErr := os.ReadDir(root)
	if successes != 1 || collisions != 1 || err != nil || (string(got) != "first" && string(got) != "second") || listErr != nil || len(entries) != 1 {
		t.Fatalf("successes=%d collisions=%d data=%q entries=%v errs=%v/%v", successes, collisions, got, entries, err, listErr)
	}
}

func TestCreateGrantBoundedAttemptsAndBytes(t *testing.T) {
	root := t.TempDir()
	at := token.Pos{File: "main.nutria", Line: 1, Column: 1}
	newMachine := func(steps int) *machine {
		return &machine{root: root, createGrants: &nativeCreateGrants{names: map[string]struct{}{"out": {}}}, stepBudgetDelta: steps - DefaultRunSteps}
	}
	run := func(m *machine, contents string) (r inputResult, err error) {
		defer m.captureDiagnostic(&err)
		r = m.tryCreateNative(at, "out", contents).(inputResult)
		return
	}
	limit := 1 + (sourceLimit+15)/16
	content := strings.Repeat("x", sourceLimit)
	m := newMachine(limit - 1)
	if _, err := run(m, content); err == nil {
		t.Fatal("accepted insufficient budget")
	} else if d, ok := err.(*token.Diagnostic); !ok || d.Code != token.StepLimit {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, "out")); !os.IsNotExist(err) {
		t.Fatalf("published before charging: %v", err)
	}
	m = newMachine(limit)
	if r, err := run(m, content); err != nil || r.failure != nil || r.value != true || m.steps != limit {
		t.Fatalf("%+v %v steps %d", r, err, m.steps)
	}
	data, err := os.ReadFile(filepath.Join(root, "out"))
	if err != nil || string(data) != content {
		t.Fatalf("wrote %d bytes: %v", len(data), err)
	}
	m = newMachine(DefaultRunSteps)
	for i := 0; i < maxEmbeddedCreateAttempts; i++ {
		r, err := run(m, "")
		if err != nil || r.failure == nil || r.failure.code != "already_exists" {
			t.Fatalf("attempt %d: %+v, %v", i, r, err)
		}
	}
	if _, err := run(m, ""); err == nil || !strings.Contains(err.Error(), "attempt limit") {
		t.Fatalf("129th attempt %v", err)
	}
	for _, bad := range []string{content + "!", "\xff"} {
		m = newMachine(DefaultRunSteps)
		if _, err := run(m, bad); err == nil || m.createGrants.attempts != 0 {
			t.Fatalf("invalid contents accepted or charged: %v", err)
		}
	}
}
