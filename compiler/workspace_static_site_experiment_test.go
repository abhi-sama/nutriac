//go:build nutria_experimental_workspace && (darwin || linux)

package compiler

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Materialize the independently pinned #166 inputs; use #168 ByteLen archive as
// the current host-tar baseline. Add only a workspace-output branch to a copy
// of main. The immutable original benchmark and digest oracles stay unchanged.
func workspaceStaticFixture(tb testing.TB, tc staticSiteCase) (staticSiteFixture, WorkspaceSnapshotOptions, map[string]string) {
	tb.Helper()
	f := prepareStaticSiteByteLen(tb, tc.posts)
	var out bytes.Buffer
	if err := f.run(&out, "tar", MaxRunSteps); err != nil {
		tb.Fatal(err)
	}
	checkStaticSiteDigest(tb, tc, out.Bytes())
	checkStaticSiteTar(tb, tc.posts, out.Bytes())
	want := map[string]string{}
	tarReader := tar.NewReader(bytes.NewReader(out.Bytes()))
	for {
		h, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			tb.Fatal(err)
		}
		v, err := io.ReadAll(tarReader)
		if err != nil {
			tb.Fatal(err)
		}
		want[h.Name] = workspaceHash(string(v))
	}
	return f, workspaceStaticOptions(tb, f), want
}

func workspaceStaticOptions(tb testing.TB, f staticSiteFixture) WorkspaceSnapshotOptions {
	tb.Helper()
	root := filepath.Dir(f.entry)
	options := WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{}, Inputs: map[string]string{}}
	for _, name := range staticSiteSources {
		if filepath.Ext(name) != ".nutria" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			tb.Fatal(err)
		}
		options.Sources[name] = string(data)
	}
	for _, name := range f.grants {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			tb.Fatal(err)
		}
		options.Inputs[name] = string(data)
	}
	main := options.Sources["main.nutria"]
	const marker = `    else { cli.Fail("expected tar or book") }`
	if strings.Count(main, marker) != 1 {
		tb.Fatal("pinned Main branch changed")
	}
	main = strings.Replace(main, "import (enc/json", "import (io/workspace, core/result, enc/json", 1)
	main = strings.Replace(main, marker, `    elseif Len(args) == 1 && (args[0] == "workspace" || args[0] == "nested") {
        let prefix = ""
        if args[0] == "nested" {
            outputOK(workspace.TryMkdir("site"))
            outputOK(workspace.TryMkdir("site/pages"))
            prefix = "site/pages/"
        }
        for name, body := pages { outputOK(workspace.TryCreate(prefix + name, body)) }
    }
    else { cli.Fail("unknown mode") }`, 1)
	main += "\nfun outputOK(r) { if !result.Ok(r) { cli.Fail(result.Code(r)) } }\n"
	options.Sources["main.nutria"] = main
	return options
}
func workspaceStaticVerify(tb testing.TB, r *WorkspaceResult, want map[string]string, nested bool) {
	tb.Helper()
	if r == nil {
		tb.Fatal("nil workspace")
	}
	m, _ := r.Manifest()
	prefix := ""
	dirs := 0
	if nested {
		prefix = "site/pages/"
		dirs = 2
	}
	if m.TotalFiles != len(want) || m.TotalDirectories != dirs {
		tb.Fatalf("manifest counts %d/%d", m.TotalFiles, m.TotalDirectories)
	}
	for _, e := range m.Files {
		if e.Kind == "directory" {
			if !nested || e.Path != "site" && e.Path != "site/pages" {
				tb.Fatal(e)
			}
			continue
		}
		if !strings.HasPrefix(e.Path, prefix) || want[strings.TrimPrefix(e.Path, prefix)] != e.SHA256 {
			tb.Fatalf("unexpected digest %s %s", e.Path, e.SHA256)
		}
		data, ok := r.File(e.Path)
		if !ok || workspaceHash(data) != e.SHA256 {
			tb.Fatal("frozen bytes differ", e.Path)
		}
	}
}
func TestWorkspaceStaticSiteParity(t *testing.T) {
	for _, tc := range staticSiteCases {
		if tc.mode != "tar" {
			continue
		}
		t.Run(strconv.Itoa(tc.posts), func(t *testing.T) {
			_, o, want := workspaceStaticFixture(t, tc)
			s, err := SealWorkspace(o)
			if err != nil {
				t.Fatal(err)
			}
			// Remove live input dependency: RunWorkspace only sees a sealed snapshot.
			tarOut, err := RunWorkspace(context.Background(), s, WorkspaceRunOptions{Args: []string{"tar"}, MaxSteps: MaxRunSteps})
			if err != nil {
				t.Fatal(err)
			}
			checkStaticSiteDigest(t, tc, []byte(tarOut.Stdout()))
			for _, mode := range []string{"workspace", "nested"} {
				r, err := RunWorkspace(context.Background(), s, WorkspaceRunOptions{Args: []string{mode}, MaxSteps: MaxRunSteps})
				if err != nil {
					t.Fatal(err)
				}
				workspaceStaticVerify(t, r, want, mode == "nested")
				m, _ := r.Manifest()
				t.Logf("posts=%d mode=%s files=%d bytes=%d steps=%d ops=%d", tc.posts, mode, m.TotalFiles, m.TotalBytes, m.Steps, m.Operations)
				if tc.posts == 7 || tc.posts == 200 {
					dest := filepath.Join(canonicalTemp(t), "dist")
					if err := PublishWorkspace(context.Background(), r, dest, allowPublication); err != nil {
						t.Fatal(err)
					}
					for name, sum := range want {
						if mode == "nested" {
							name = "site/pages/" + name
						}
						data, err := os.ReadFile(filepath.Join(dest, name))
						if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != sum {
							t.Fatalf("published %s: %v", name, err)
						}
					}
				}
			}
		})
	}
}
func BenchmarkSealedWorkspace(b *testing.B) {
	for _, tc := range staticSiteCases {
		if tc.mode != "tar" || tc.posts != 25 && tc.posts != 100 && tc.posts != 200 {
			continue
		}
		b.Run(strconv.Itoa(tc.posts), func(b *testing.B) {
			f, o, want := workspaceStaticFixture(b, tc)
			s, err := SealWorkspace(o)
			if err != nil {
				b.Fatal(err)
			}
			_, inputID := s.Manifest()
			run := func(mode string) *WorkspaceResult {
				b.Helper()
				r, e := RunWorkspace(context.Background(), s, WorkspaceRunOptions{Args: []string{mode}, MaxSteps: MaxRunSteps})
				if e != nil {
					b.Fatal(e)
				}
				return r
			}
			sample := run("nested")
			workspaceStaticVerify(b, sample, want, true)
			m, digest := sample.Manifest()
			tarSample := run("tar")
			checkStaticSiteDigest(b, tc, []byte(tarSample.Stdout()))
			tarManifest, tarID := tarSample.Manifest()
			b.Run("HostByteLenTar", func(b *testing.B) { benchStaticSiteFixture(b, tc, f) })
			if len(want) <= maxCreateAttempts {
				b.Run("DirectCreate", func(b *testing.B) { benchDirectCreate(b, tc, want) })
			}
			b.Run("Seal", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					snap, err := SealWorkspace(o)
					if err != nil {
						b.Fatal(err)
					}
					b.StopTimer()
					_, d := snap.Manifest()
					if d != inputID {
						b.Fatal("snapshot differs")
					}
					b.StartTimer()
				}
			})
			b.Run("SealedTar", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					r := run("tar")
					b.StopTimer()
					_, d := r.Manifest()
					if d != tarID || workspaceHash(r.Stdout()) != tc.sha {
						b.Fatal("tar differs")
					}
					b.StartTimer()
				}
				b.ReportMetric(float64(tarManifest.Steps), "steps/op")
			})
			b.Run("RenderAndFreezeNested", func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(m.TotalBytes))
				for i := 0; i < b.N; i++ {
					r := run("nested")
					b.StopTimer()
					_, d := r.Manifest()
					if d != digest {
						b.Fatal("manifest differs")
					}
					b.StartTimer()
				}
				b.ReportMetric(float64(m.Steps), "steps/op")
			})
			parent := canonicalTemp(b)
			b.Run("PublishFrozen", func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(m.TotalBytes))
				for i := 0; i < b.N; i++ {
					dest := filepath.Join(parent, "dist")
					if err := PublishWorkspace(context.Background(), sample, dest, allowPublication); err != nil {
						b.Fatal(err)
					}
					b.StopTimer()
					verifyPublishedWorkspace(b, sample, dest)
					if err := os.RemoveAll(dest); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
				}
			})
			b.Run("SealRenderPublish", func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(m.TotalBytes))
				for i := 0; i < b.N; i++ {
					snap, err := SealWorkspace(o)
					if err != nil {
						b.Fatal(err)
					}
					r, err := RunWorkspace(context.Background(), snap, WorkspaceRunOptions{Args: []string{"nested"}, MaxSteps: MaxRunSteps})
					if err != nil {
						b.Fatal(err)
					}
					dest := filepath.Join(parent, "dist")
					if err := PublishWorkspace(context.Background(), r, dest, allowPublication); err != nil {
						b.Fatal(err)
					}
					b.StopTimer()
					_, d := r.Manifest()
					if d != digest {
						b.Fatal("manifest differs")
					}
					verifyPublishedWorkspace(b, r, dest)
					if err := os.RemoveAll(dest); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
				}
			})
		})
	}
}
func verifyPublishedWorkspace(tb testing.TB, r *WorkspaceResult, dest string) {
	tb.Helper()
	m, _ := r.Manifest()
	for _, e := range m.Files {
		p := filepath.Join(dest, e.Path)
		if e.Kind == "directory" {
			info, err := os.Stat(p)
			if err != nil || !info.IsDir() {
				tb.Fatal(p, err)
			}
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil || workspaceHash(string(data)) != e.SHA256 {
			tb.Fatal(p, err)
		}
	}
}

func directCreateFixture(tb testing.TB, tc staticSiteCase, want map[string]string) (staticSiteFixture, []string) {
	tb.Helper()
	f := prepareStaticSiteByteLen(tb, tc.posts)
	data, err := os.ReadFile(f.entry)
	if err != nil {
		tb.Fatal(err)
	}
	src := string(data)
	marker := `    else { cli.Fail("expected tar or book") }`
	if strings.Count(src, marker) != 1 {
		tb.Fatal("pinned source mismatch")
	}
	src = strings.Replace(src, "import (enc/json", "import (core/result, enc/json", 1)
	src = strings.Replace(src, marker, `    elseif Len(args) == 1 && args[0] == "direct" {
        for name, body := pages {
            let r = text.TryCreate("out/" + name, body)
            if !result.Ok(r) { cli.Fail(result.Code(r)) }
        }
    }
    else { cli.Fail("unknown mode") }`, 1)
	staticSiteWrite(tb, filepath.Dir(f.entry), "main.nutria", []byte(src))
	grants := make([]string, 0, len(want))
	for name := range want {
		grants = append(grants, "out/"+name)
	}
	sort.Strings(grants)
	return f, grants
}
func runDirectCreate(tb testing.TB, f staticSiteFixture, grants []string) {
	tb.Helper()
	if err := RunWithOptions(f.entry, io.Discard, RunOptions{Args: []string{"direct"}, AllowRead: f.grants, AllowCreate: grants, MaxSteps: MaxRunSteps}); err != nil {
		tb.Fatal(err)
	}
}
func verifyDirectCreate(tb testing.TB, dir string, want map[string]string) {
	tb.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(want) {
		tb.Fatalf("direct output count %d: %v", len(entries), err)
	}
	for name, sum := range want {
		v, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || workspaceHash(string(v)) != sum {
			tb.Fatal(name, err)
		}
	}
}
func benchDirectCreate(b *testing.B, tc staticSiteCase, want map[string]string) {
	f, g := directCreateFixture(b, tc, want)
	dest := filepath.Join(filepath.Dir(f.entry), "out")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		if err := os.Mkdir(dest, 0700); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		runDirectCreate(b, f, g)
		b.StopTimer()
		verifyDirectCreate(b, dest, want)
		if err := os.RemoveAll(dest); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}

// Fresh-process RSS harness. A separate oracle execution writes only hashes;
// the actual resource samples do not render any other workload first.
func TestWorkspaceResourceSample(t *testing.T) {
	mode := os.Getenv("NUTRIA_WORKSPACE_SAMPLE")
	if mode == "" {
		t.Skip("opt-in resource measurement")
	}
	count, err := strconv.Atoi(os.Getenv("NUTRIA_WORKSPACE_POSTS"))
	if err != nil {
		t.Fatal(err)
	}
	var tc staticSiteCase
	for _, c := range staticSiteCases {
		if c.posts == count && c.mode == "tar" {
			tc = c
			break
		}
	}
	if tc.posts == 0 {
		t.Fatal("unknown size")
	}
	oracle := os.Getenv("NUTRIA_WORKSPACE_ORACLE")
	if oracle == "" {
		t.Fatal("missing oracle path")
	}
	if mode == "oracle" {
		_, _, want := workspaceStaticFixture(t, tc)
		raw, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(oracle, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(oracle)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]string
	if err = json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	switch mode {
	case "host_tar":
		f := prepareStaticSiteByteLen(t, count)
		var b bytes.Buffer
		if err := f.run(&b, "tar", MaxRunSteps); err != nil {
			t.Fatal(err)
		}
		checkStaticSiteDigest(t, tc, b.Bytes())
	case "direct":
		f, g := directCreateFixture(t, tc, want)
		dest := filepath.Join(filepath.Dir(f.entry), "out")
		if err := os.Mkdir(dest, 0700); err != nil {
			t.Fatal(err)
		}
		runDirectCreate(t, f, g)
		verifyDirectCreate(t, dest, want)
	case "workspace":
		f := prepareStaticSiteByteLen(t, count)
		o := workspaceStaticOptions(t, f)
		s, err := SealWorkspace(o)
		if err != nil {
			t.Fatal(err)
		}
		r, err := RunWorkspace(context.Background(), s, WorkspaceRunOptions{Args: []string{"nested"}, MaxSteps: MaxRunSteps})
		if err != nil {
			t.Fatal(err)
		}
		workspaceStaticVerify(t, r, want, true)
		dest := filepath.Join(canonicalTemp(t), "dist")
		if err := PublishWorkspace(context.Background(), r, dest, allowPublication); err != nil {
			t.Fatal(err)
		}
		verifyPublishedWorkspace(t, r, dest)
	default:
		t.Fatal("unknown sample mode", mode)
	}
}
