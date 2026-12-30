//go:build nutria_experimental_workspace && (darwin || linux)

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/compiler"
)

// Materialize the public frozen v1 fixture without modifying its originals.
// The same explicit output branch as the compiler's workspace parity test is
// the only change to the renderer. The seven-post independent per-file hashes
// remain the CLI publication oracle.
func workspaceCLIStaticFixture(t testing.TB, posts int) (workspaceCLIFixture, workspaceCLIInput) {
	t.Helper()
	f := makeWorkspaceCLIFixture(t)
	fixture := "../../compiler/testdata/benchmarks/v1/static_site"
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(fixture, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	p := workspaceCLIInput{entry: "main.nutria", sources: []string{"archive.nutria", "main.nutria", "markup.nutria", "pages.nutria"}, inputs: []string{"about.md", "site.json", "style.css", "manifest.json"}, expected: map[string]string{}}
	write := func(name, content string) {
		workspaceCLIWrite(t, f.root, name, content)
		p.expected[name] = fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	}
	for _, name := range p.sources {
		data := read(name)
		if name == "archive.nutria" {
			raw, err := os.ReadFile("../../compiler/testdata/benchmarks/v1/static_site_byte_len/archive.nutria")
			if err != nil {
				t.Fatal(err)
			}
			data = string(raw)
		}
		if name == "main.nutria" {
			const marker = `    else { cli.Fail("expected tar or book") }`
			if strings.Count(data, marker) != 1 {
				t.Fatal("frozen main branch changed")
			}
			data = strings.Replace(data, "import (enc/json", "import (io/workspace, core/result, enc/json", 1)
			data = strings.Replace(data, marker, `    elseif Len(args) == 1 && args[0] == "nested" {
        outputOK(workspace.TryMkdir("site"))
        outputOK(workspace.TryMkdir("site/pages"))
        for name, body := pages { outputOK(workspace.TryCreate("site/pages/" + name, body)) }
    }
    else { cli.Fail("unknown mode") }`, 1)
			data += "\nfun outputOK(r) { if !result.Ok(r) { cli.Fail(result.Code(r)) } }\n"
		}
		write(name, data)
	}
	for _, name := range []string{"about.md", "site.json", "style.css"} {
		write(name, read(name))
	}
	type post struct {
		Path  string `json:"path"`
		Slug  string `json:"slug"`
		Cover int    `json:"cover"`
		Draft bool   `json:"draft"`
	}
	var list []post
	for i := 0; i < posts; i++ {
		slug := fmt.Sprintf("item-%03d", i+1)
		name := "content/" + slug + ".md"
		write(name, read(fmt.Sprintf("content/story-%02d.md", i%7+1)))
		p.inputs = append(p.inputs, name)
		list = append(list, post{name, slug, i % 7, false})
	}
	write("content/draft.md", read("content/draft.md"))
	p.inputs = append(p.inputs, "content/draft.md")
	list = append(list, post{"content/draft.md", "draft", 0, true})
	data, err := json.Marshal(struct {
		Posts []post `json:"posts"`
	}{list})
	if err != nil {
		t.Fatal(err)
	}
	write("manifest.json", string(data))
	manifest, err := json.Marshal(struct {
		Version int               `json:"version"`
		Entry   string            `json:"entry"`
		Sources []string          `json:"sources"`
		Inputs  []string          `json:"inputs"`
		Digests map[string]string `json:"expected_sha256"`
	}{1, p.entry, p.sources, p.inputs, p.expected})
	if err != nil {
		t.Fatal(err)
	}
	workspaceCLIWrite(t, f.control, "manifest.json", string(manifest))
	p, err = parseWorkspaceInput(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return f, p
}

func TestWorkspaceCLIStaticSitePublication(t *testing.T) {
	f, _ := workspaceCLIStaticFixture(t, 7)
	var want map[string]string
	data, err := os.ReadFile("../../compiler/testdata/benchmarks/v1/static_site/golden-tar7.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	// Explicit CI policy, not a guest grant.
	policy := fmt.Sprintf(`{"version":1,"destination":%q,"max_files":24,"max_bytes":1048576,"max_directories":2,"extensions":[".html",".xml",".svg",".css"]}`, f.destination)
	workspaceCLIWrite(t, f.control, "policy.json", policy)
	r, _ := workspaceCLIExecute(t, f.args("--destination", f.destination, "--policy", filepath.Join(f.control, "policy.json"), "--", "nested"), "", 0)
	if !r.Published || r.Manifest.TotalFiles != len(want) || r.Manifest.TotalDirectories != 2 {
		t.Fatalf("wrong frozen counts: %+v", r.Manifest)
	}
	dirs := map[string]bool{"site": true, "site/pages": true}
	for _, e := range r.Manifest.Files {
		if e.Kind == "directory" {
			if !dirs[e.Path] {
				t.Fatalf("unexpected directory %s", e.Path)
			}
			delete(dirs, e.Path)
			continue
		}
		name, ok := strings.CutPrefix(e.Path, "site/pages/")
		hash, exists := want[name]
		if !ok || !exists {
			t.Fatalf("unexpected published path %s", e.Path)
		}
		body, err := os.ReadFile(filepath.Join(f.destination, e.Path))
		if err != nil || hash != e.SHA256 || fmt.Sprintf("%x", sha256.Sum256(body)) != hash {
			t.Fatalf("published %s differs from pinned oracle: %v", e.Path, err)
		}
		delete(want, name)
	}
	if len(want) != 0 || len(dirs) != 0 {
		t.Fatal("missing expected published paths", want, dirs)
	}
	t.Logf("published %d files; %d bytes; %d billed steps", r.Manifest.TotalFiles, r.Manifest.TotalBytes, r.Manifest.Steps)
}

func BenchmarkWorkspaceCLI(b *testing.B) {
	ctx := context.Background()
	for _, posts := range []int{25, 200} {
		b.Run(fmt.Sprintf("Posts%d", posts), func(b *testing.B) {
			f, p := workspaceCLIStaticFixture(b, posts)
			s, err := acquireWorkspace(ctx, f.root, p)
			if err != nil {
				b.Fatal(err)
			}
			opts := compiler.WorkspaceRunOptions{Args: []string{"nested"}, MaxSteps: compiler.MaxRunSteps}
			expected, err := compiler.RunWorkspace(ctx, s, opts)
			if err != nil {
				b.Fatal(err)
			}
			m, digest := expected.Manifest()
			var report bytes.Buffer
			args := f.args("--max-steps", fmt.Sprint(compiler.MaxRunSteps), "--", "nested")[1:]
			if code := runWorkspaceCLIContext(ctx, args, strings.NewReader(""), &report, io.Discard); code != 0 {
				b.Fatal("CLI preview failed")
			}
			var actual workspaceCLIResult
			if err := json.Unmarshal(report.Bytes(), &actual); err != nil || actual.Digest != digest || actual.Manifest.Steps != m.Steps {
				b.Fatal("CLI and Go results differ", err)
			}

			verify := func(r *compiler.WorkspaceResult) {
				_, got := r.Manifest()
				if got != digest {
					b.Fatal("manifest changed")
				}
			}
			b.Run("AcquisitionAndSeal", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if _, err := acquireWorkspace(ctx, f.root, p); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("SealedGoRun", func(b *testing.B) {
				b.ReportAllocs()
				b.ReportMetric(float64(m.Steps), "steps/op")
				for i := 0; i < b.N; i++ {
					r, err := compiler.RunWorkspace(ctx, s, opts)
					if err != nil {
						b.Fatal(err)
					}
					verify(r)
				}
			})
			b.Run("CLIPreview", func(b *testing.B) {
				b.ReportAllocs()
				b.ReportMetric(float64(m.Steps), "steps/op")
				for i := 0; i < b.N; i++ {
					if code := runWorkspaceCLIContext(ctx, args, strings.NewReader(""), io.Discard, io.Discard); code != 0 {
						b.Fatal("CLI failed", code)
					}
				}
			})
		})
	}
}
