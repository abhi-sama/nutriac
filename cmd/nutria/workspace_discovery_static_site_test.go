//go:build nutria_experimental_workspace && (darwin || linux)

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/compiler"
)

// Additive discovery branch of the pinned SSG workload. Content ordering,
// slugs/covers and every generated output byte remain identical. The
// original frozen fixture/manifest source and hashes are not modified.
func discoveryStaticSite(t testing.TB, posts int) (workspaceCLIFixture, workspaceCLIInput, workspaceCLIFixture, workspaceCLIInput) {
	t.Helper()
	baseline, bp := workspaceCLIStaticFixture(t, posts)
	candidate, cp := workspaceCLIStaticFixture(t, posts)
	main, err := os.ReadFile(filepath.Join(candidate.root, "main.nutria"))
	if err != nil {
		t.Fatal(err)
	}
	const old = `    let manifest = json.Load("manifest.json")
    let entries = readPosts(manifest["posts"])`
	if strings.Count(string(main), old) != 1 {
		t.Fatal("frozen entry changed")
	}
	src := strings.Replace(string(main), old, `    let entries = discoverPosts()`, 1) + `
fun discoverPosts() List {
    let found = workspace.ListInputs("content")
    let out = []
    for i, name := found {
        let slug = text.Split(text.Split(name, "/")[1], ".")[0]
        list.Append(out, parse(name, slug, i % 7))
    }
    return list.Sorted(out, fun(a, b) {
        if a.date == b.date { return a.slug < b.slug }
        return a.date > b.date
    })
}
`
	workspaceCLIWrite(t, candidate.root, "main.nutria", src)
	cp.expected["main.nutria"] = fmt.Sprintf("%x", sha256.Sum256([]byte(src)))
	var inputs, names []string
	for _, name := range cp.inputs {
		if strings.HasPrefix(name, "content/item-") {
			names = append(names, name)
			continue
		}
		if name == "manifest.json" || name == "content/draft.md" {
			delete(cp.expected, name)
			continue
		}
		inputs = append(inputs, name)
	}
	sort.Strings(names)
	cp.inputs = inputs
	cp.discovery = []workspaceDiscoveryRule{{directory: "content", pattern: "item-*.md", read: true}}
	raw, err := json.Marshal(names)
	if err != nil {
		t.Fatal(err)
	}
	cp.expectedListings = map[string]string{"content": fmt.Sprintf("%x", sha256.Sum256(raw))}
	manifest, err := json.Marshal(map[string]any{
		"version": 1, "entry": cp.entry, "sources": cp.sources, "inputs": cp.inputs,
		"discover":        []map[string]any{{"directory": "content", "pattern": "item-*.md", "read": true}},
		"expected_sha256": cp.expected, "expected_listing_sha256": cp.expectedListings,
	})
	if err != nil {
		t.Fatal(err)
	}
	workspaceCLIWrite(t, candidate.control, "manifest.json", string(manifest))
	cp, err = parseWorkspaceInput(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return baseline, bp, candidate, cp
}
func equalWorkspaceDiscoveryOutputs(t testing.TB, a, b compiler.WorkspaceManifest) {
	t.Helper()
	if a.TotalFiles != b.TotalFiles || a.TotalDirectories != b.TotalDirectories || a.TotalBytes != b.TotalBytes || len(a.Files) != len(b.Files) {
		t.Fatal("output totals differ")
	}
	for i, e := range a.Files {
		if e != b.Files[i] {
			t.Fatalf("output differs: %+v vs %+v", e, b.Files[i])
		}
	}
}
func TestWorkspaceCLIDiscoveryStaticSiteParity(t *testing.T) {
	for _, posts := range []int{7, 200} {
		t.Run(fmt.Sprint(posts), func(t *testing.T) {
			base, _, candidate, _ := discoveryStaticSite(t, posts)
			a, _ := workspaceCLIExecute(t, base.args("--max-steps", fmt.Sprint(compiler.MaxRunSteps), "--", "nested"), "", 0)
			b, _ := workspaceCLIExecute(t, candidate.args("--max-steps", fmt.Sprint(compiler.MaxRunSteps), "--", "nested"), "", 0)
			equalWorkspaceDiscoveryOutputs(t, a.Manifest, b.Manifest)
			if a.Manifest.InputSnapshot == b.Manifest.InputSnapshot {
				t.Fatal("discovery authority not reflected in snapshot identity")
			}
			if posts == 7 {
				var want map[string]string
				raw, err := os.ReadFile("../../compiler/testdata/benchmarks/v1/static_site/golden-tar7.json")
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(raw, &want); err != nil {
					t.Fatal(err)
				}
				for _, e := range b.Manifest.Files {
					if e.Kind == "directory" {
						continue
					}
					name, ok := strings.CutPrefix(e.Path, "site/pages/")
					if !ok || want[name] != e.SHA256 {
						t.Fatalf("pinned oracle mismatch %s", e.Path)
					}
					delete(want, name)
				}
				if len(want) != 0 {
					t.Fatal("missing expected output")
				}
			}
			t.Logf("%d posts: %d files %d bytes; explicit %d steps vs discovery %d", posts, b.Manifest.TotalFiles, b.Manifest.TotalBytes, a.Manifest.Steps, b.Manifest.Steps)
		})
	}
}

func BenchmarkWorkspaceCLIDiscovery(b *testing.B) {
	ctx := context.Background()
	for _, posts := range []int{25, 200} {
		b.Run(fmt.Sprintf("Posts%d", posts), func(b *testing.B) {
			base, bp, candidate, cp := discoveryStaticSite(b, posts)
			opts := compiler.WorkspaceRunOptions{Args: []string{"nested"}, MaxSteps: compiler.MaxRunSteps}
			sa, err := acquireWorkspace(ctx, base.root, bp)
			if err != nil {
				b.Fatal(err)
			}
			sb, err := acquireWorkspace(ctx, candidate.root, cp)
			if err != nil {
				b.Fatal(err)
			}
			ra, err := compiler.RunWorkspace(ctx, sa, opts)
			if err != nil {
				b.Fatal(err)
			}
			rb, err := compiler.RunWorkspace(ctx, sb, opts)
			if err != nil {
				b.Fatal(err)
			}
			a, _ := ra.Manifest()
			z, _ := rb.Manifest()
			equalWorkspaceDiscoveryOutputs(b, a, z)
			for _, x := range []struct {
				name  string
				f     workspaceCLIFixture
				p     workspaceCLIInput
				steps int
			}{{"Explicit", base, bp, a.Steps}, {"Discovery", candidate, cp, z.Steps}} {
				b.Run(x.name+"/Acquisition", func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						if _, err := acquireWorkspace(ctx, x.f.root, x.p); err != nil {
							b.Fatal(err)
						}
					}
				})
				b.Run(x.name+"/Run", func(b *testing.B) {
					b.ReportAllocs()
					b.ReportMetric(float64(x.steps), "steps/op")
					for i := 0; i < b.N; i++ {
						s, err := acquireWorkspace(ctx, x.f.root, x.p)
						if err != nil {
							b.Fatal(err)
						}
						r, err := compiler.RunWorkspace(ctx, s, opts)
						if err != nil {
							b.Fatal(err)
						}
						m, _ := r.Manifest()
						equalWorkspaceDiscoveryOutputs(b, a, m)
					}
				})
			}
		})
	}
}
