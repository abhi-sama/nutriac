package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const exampleBaseline = `{"darwin-amd64":100,"darwin-arm64":100,"linux-amd64":101,"linux-arm64":100}`

func TestBudgetBoundary(t *testing.T) {
	for _, tt := range []struct{ baseline, want int64 }{{100, 107}, {101, 108}, {3_000_000, 3_210_000}, {3_205_460, 3_429_842}} {
		if got := budget(tt.baseline); got != tt.want {
			t.Fatalf("baseline %d: got %d, want %d", tt.baseline, got, tt.want)
		}
	}
}

func TestValidatedBaseline(t *testing.T) {
	for _, bad := range []string{
		`[]`, `{}`, exampleBaseline + "{}",
		strings.Replace(exampleBaseline, `"darwin-arm64"`, `"darwin-amd64"`, 1),
		strings.Replace(exampleBaseline, `"darwin-arm64"`, `"windows-amd64"`, 1),
		strings.Replace(exampleBaseline, "100", "0", 1),
	} {
		if _, err := validatedBaseline(strings.NewReader(bad)); err == nil {
			t.Fatalf("accepted invalid baseline: %s", bad)
		}
	}
	if _, err := validatedBaseline(strings.NewReader(exampleBaseline)); err != nil {
		t.Fatal(err)
	}
}

func TestCheckFailsOverBudgetAndMissingTarget(t *testing.T) {
	dir := t.TempDir()
	baseline := make(map[string]int64)
	for _, target := range targets {
		path := filepath.Join(dir, "nutria-"+target)
		if err := os.WriteFile(path, []byte("a small sample executable"), 0600); err != nil {
			t.Fatal(err)
		}
		n, err := measureFile(path)
		if err != nil {
			t.Fatal(err)
		}
		again, err := measureFile(path)
		if err != nil || again != n {
			t.Fatalf("unstable gzip size %d vs %d: %v", n, again, err)
		}
		baseline[target] = n
	}
	var out bytes.Buffer
	if err := check(dir, baseline, &out); err != nil || strings.Count(out.String(), "PASS") != len(targets) {
		t.Fatalf("expected all targets to pass: %v\n%s", err, &out)
	}
	baseline["darwin-amd64"] /= 2
	out.Reset()
	if err := check(dir, baseline, &out); err == nil || !strings.Contains(err.Error(), "darwin-amd64") || strings.Count(out.String(), "FAIL") != 1 {
		t.Fatalf("expected exactly the oversized target to fail: %v\n%s", err, &out)
	}
	if err := os.Remove(filepath.Join(dir, "nutria-linux-arm64")); err != nil {
		t.Fatal(err)
	}
	if err := check(dir, baseline, &out); err == nil {
		t.Fatal("missing executable passed")
	}
}
