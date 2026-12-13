package main

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	nutria "github.com/nutria-lang/nutriac"
)

func TestAttemptPublishesBeforeCancellationAndRetryUsesFreshStorage(t *testing.T) {
	job := &fileJob{inputs: fstest.MapFS{
		"first.txt": {Data: []byte("first")},
		"retry.txt": {Data: []byte("second")},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := job.attempt(ctx, summaryScript, []string{"first.txt"}, cancel)
	second := job.attempt(context.Background(), summaryScript, []string{"retry.txt"}, nil)
	if first != 1 || second != 2 {
		t.Fatalf("attempt IDs: %d, %d", first, second)
	}
	a, b := job.results[0], job.results[1]
	if !errors.Is(a.err, context.Canceled) || b.err != nil {
		t.Fatalf("unexpected outcomes: %+v / %+v", a, b)
	}
	if len(a.files) != 1 || a.files["summary.json"] != `{"characters":5}` ||
		len(b.files) != 1 || b.files["summary.json"] != `{"characters":6}` {
		t.Fatalf("unexpected files: %v / %v", a.files, b.files)
	}
}

func TestAttemptCanceledBeforePublication(t *testing.T) {
	job := &fileJob{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	job.attempt(ctx, summaryScript, nil, nil)
	result := job.results[0]
	if !errors.Is(result.err, context.Canceled) || len(result.files) != 0 {
		t.Fatalf("unexpected outcome: %+v", result)
	}
}

func TestAttemptProfileHasNoAmbientInputOrNetwork(t *testing.T) {
	job := &fileJob{inputs: fstest.MapFS{}}
	job.attempt(context.Background(), summaryScript, []string{"summary.json"}, nil)
	wantDiagnostic(t, job.results[0], "N3023")

	const https = "pkg main\nimport net/http\nfun Main() { http.TryGetJSON(\"https://example.org/\") }"
	job.attempt(context.Background(), https, nil, nil)
	wantDiagnostic(t, job.results[1], "N3004")
}

func wantDiagnostic(t *testing.T, result attemptResult, code string) {
	t.Helper()
	var d *nutria.Diagnostic
	if !errors.As(result.err, &d) || d.Code != code || d.At.Line < 1 || len(result.files) != 0 {
		t.Fatalf("wanted %s at a source line and no files; got %+v", code, result)
	}
}

func TestAttemptStorageDoesNotClobber(t *testing.T) {
	s := attemptStorage{files: map[string]string{}}
	ctx := context.Background()
	if err := s.CreateFile(ctx, "summary.json", "original"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateFile(ctx, "summary.json", "new"); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("duplicate: %v", err)
	}
	if s.files["summary.json"] != "original" || s.bytes != len("original") {
		t.Fatalf("unexpected storage: %+v", s)
	}
}
