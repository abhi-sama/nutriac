// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

//go:build darwin || linux

package compiler

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const staticSiteByteLenArchiveSHA = "9d0da1074bbf956ab741738a932429ee287719375874d86811a04088a810bd57"

func staticSiteByteLenArchive(tb testing.TB) []byte {
	tb.Helper()
	raw, err := os.ReadFile(filepath.Join(benchmarkFixtureDir, "static_site_byte_len", "archive.nutria"))
	if err != nil {
		tb.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(raw)); got != staticSiteByteLenArchiveSHA {
		tb.Fatalf("ByteLen variant changed: %s", got)
	}
	return raw
}

// Validate the original frozen source/input digests first; overlay only
// archive.nutria in the disposable copy. The pinned v1 remains untouched.
func prepareStaticSiteByteLen(tb testing.TB, n int) staticSiteFixture {
	tb.Helper()
	f := prepareStaticSite(tb, n)
	staticSiteWrite(tb, filepath.Dir(f.entry), "archive.nutria", staticSiteByteLenArchive(tb))
	return f
}

func TestStaticSiteByteLenParity(t *testing.T) {
	for _, tc := range staticSiteCases {
		if tc.mode != "tar" {
			continue
		}
		t.Run(fmt.Sprint(tc.posts), func(t *testing.T) {
			base := prepareStaticSite(t, tc.posts)
			candidate := prepareStaticSiteByteLen(t, tc.posts)
			var old, next bytes.Buffer
			oldSteps, err := base.measured(&old, tc.mode)
			if err != nil {
				t.Fatal(err)
			}
			newSteps, err := candidate.measured(&next, tc.mode)
			if err != nil {
				t.Fatal(err)
			}
			checkStaticSiteDigest(t, tc, old.Bytes())
			checkStaticSiteDigest(t, tc, next.Bytes())
			if !bytes.Equal(old.Bytes(), next.Bytes()) {
				t.Fatal("archive variants differ")
			}
			checkStaticSiteTar(t, tc.posts, next.Bytes())
			var public bytes.Buffer
			if err = candidate.run(&public, tc.mode, newSteps); err != nil || !bytes.Equal(next.Bytes(), public.Bytes()) {
				t.Fatalf("exact budget: %v", err)
			}
			public.Reset()
			if err = candidate.run(&public, tc.mode, newSteps-1); !staticSiteStepLimit(err) {
				t.Fatalf("one-step-lower budget: %v", err)
			}
			public.Reset()
			defaultErr := candidate.run(&public, tc.mode, 0)
			if newSteps <= DefaultRunSteps {
				if defaultErr != nil || !bytes.Equal(next.Bytes(), public.Bytes()) {
					t.Fatalf("default run: %v", defaultErr)
				}
			} else if !staticSiteStepLimit(defaultErr) {
				t.Fatalf("expected default step limit, got %v", defaultErr)
			}
			t.Logf("posts=%d baseline_steps=%d variant_steps=%d default_success=%v output=%d", tc.posts, oldSteps, newSteps, defaultErr == nil, next.Len())
		})
	}
}

// All three first entries have 510 scalars but are 511/512/513 bytes.
// The second entry catches wrong padding/offsets as well as truncation.
func TestStaticSiteByteLenTarBoundaries(t *testing.T) {
	baseline := staticSiteRead(t, "archive.nutria")
	variant := staticSiteByteLenArchive(t)
	for _, tc := range []struct {
		suffix string
		bytes  int
	}{{"é", 511}, {"界", 512}, {"🙂", 513}} {
		t.Run(fmt.Sprint(tc.bytes), func(t *testing.T) {
			var outputs [2][]byte
			for i, code := range [][]byte{baseline, variant} {
				root := t.TempDir()
				staticSiteWrite(t, root, "archive.nutria", code)
				program := fmt.Sprintf(`pkg main
import io/text
fun Main() {
    let payload = text.Repeat("a",509) + %q
    archive({"first.txt": payload, "sentinel.txt": "next entry"})
}
`, tc.suffix)
				entry := source(t, root, "main.nutria", program)
				var out bytes.Buffer
				if err := RunWithOptions(entry, &out, RunOptions{AllowRead: []string{}}); err != nil {
					t.Fatal(err)
				}
				outputs[i] = out.Bytes()
				r := tar.NewReader(bytes.NewReader(out.Bytes()))
				h, err := r.Next()
				if err != nil || h.Name != "first.txt" || h.Size != int64(tc.bytes) {
					t.Fatalf("bad first header %v %v", h, err)
				}
				first, err := io.ReadAll(r)
				want := strings.Repeat("a", 509) + tc.suffix
				if err != nil || string(first) != want {
					t.Fatalf("first payload differs (%d bytes)", len(first))
				}
				h, err = r.Next()
				if err != nil || h.Name != "sentinel.txt" || h.Size != 10 {
					t.Fatalf("sentinel header %v %v", h, err)
				}
				data, err := io.ReadAll(r)
				if err != nil || string(data) != "next entry" {
					t.Fatal("sentinel payload mismatch")
				}
				if _, err = r.Next(); err != io.EOF {
					t.Fatalf("expected EOF: %v", err)
				}
				nextHeader := 512 + ((tc.bytes+511)/512)*512
				if string(out.Bytes()[nextHeader:nextHeader+len("sentinel.txt")]) != "sentinel.txt" {
					t.Fatalf("wrong tar block alignment: %d", nextHeader)
				}
			}
			if !bytes.Equal(outputs[0], outputs[1]) {
				t.Fatal("boundary archives differ")
			}
		})
	}
}

func BenchmarkStaticSiteByteLen(b *testing.B) {
	for _, tc := range staticSiteCases {
		tc := tc
		if tc.mode != "tar" {
			continue
		}
		b.Run(fmt.Sprintf("Tar%d", tc.posts), func(b *testing.B) {
			benchStaticSiteFixture(b, tc, prepareStaticSiteByteLen(b, tc.posts))
		})
	}
}
