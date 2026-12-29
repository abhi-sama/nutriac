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
	for _, tt := range []struct{ baseline, want int64 }{{100, 108}, {101, 109}, {200, 216}, {3_000_000, 3_240_000}, {3_205_460, 3_461_896}} {
		if got := budget(tt.baseline, maxGrowthBasisPoints); got != tt.want {
			t.Fatalf("baseline %d: got %d, want %d", tt.baseline, got, tt.want)
		}
	}
}

func TestAcceleratedBudgetBoundary(t *testing.T) {
	if got := budget(3_205_460, acceleratedMaxGrowthBasisPoints); got != 3_503_567 {
		t.Fatalf("accelerated limit changed: %d", got)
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
	if err := check(dir, baseline, &out, false); err != nil || strings.Count(out.String(), "PASS") != len(targets) {
		t.Fatalf("expected all targets to pass: %v\n%s", err, &out)
	}
	baseline["darwin-amd64"] /= 2
	out.Reset()
	if err := check(dir, baseline, &out, false); err == nil || !strings.Contains(err.Error(), "darwin-amd64") || strings.Count(out.String(), "FAIL") != 1 {
		t.Fatalf("expected exactly the oversized target to fail: %v\n%s", err, &out)
	}
	if err := os.Remove(filepath.Join(dir, "nutria-linux-arm64")); err != nil {
		t.Fatal(err)
	}
	if err := check(dir, baseline, &out, false); err == nil {
		t.Fatal("missing executable passed")
	}
}

func TestAcceleratedProfileSeparateGate(t *testing.T) {
	dir := t.TempDir()
	baseline := make(map[string]int64)
	// Pick a payload large enough to distinguish integer-rounded 8.0% and 9.3%.
	payload := make([]byte, 4096)
	for i := range payload {
		payload[i] = byte((i*i + 97*i + i/17) % 251)
	}
	for _, target := range targets {
		name := filepath.Join(dir, "nutria-accelerated-"+target)
		if err := os.WriteFile(name, payload, 0600); err != nil {
			t.Fatal(err)
		}
		size, err := measureFile(name)
		if err != nil {
			t.Fatal(err)
		}
		base := size * 1000 / 1086
		if size <= budget(base, maxGrowthBasisPoints) || size > budget(base, acceleratedMaxGrowthBasisPoints) {
			t.Fatalf("test payload %d does not distinguish gates for baseline %d", size, base)
		}
		baseline[target] = base
		if err := os.WriteFile(filepath.Join(dir, "nutria-"+target), payload, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := check(dir, baseline, &out, false); err == nil || strings.Count(out.String(), "FAIL") != len(targets) {
		t.Fatalf("stock gate accepted accelerated-size payload: %v\n%s", err, &out)
	}
	out.Reset()
	if err := check(dir, baseline, &out, true); err != nil || strings.Count(out.String(), "PASS") != len(targets) {
		t.Fatalf("accelerated gate rejected payload: %v\n%s", err, &out)
	}
	if err := os.Remove(filepath.Join(dir, "nutria-accelerated-linux-arm64")); err != nil {
		t.Fatal(err)
	}
	if err := check(dir, baseline, &out, true); err == nil {
		t.Fatal("missing accelerated executable passed using stock file")
	}
	// Passing the accelerated threshold must not accept arbitrarily large files.
	baseline["darwin-amd64"] /= 2
	if err := os.WriteFile(filepath.Join(dir, "nutria-accelerated-linux-arm64"), payload, 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := check(dir, baseline, &out, true); err == nil || strings.Count(out.String(), "FAIL") != 1 {
		t.Fatalf("expected accelerated gate to reject oversized target: %v\n%s", err, &out)
	}
}
