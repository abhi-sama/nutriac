//go:build nutria_experimental_workspace

package compiler

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/nutria-lang/nutriac/token"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func workspaceSnapshotTest(t testing.TB, src string, inputs map[string]string) *WorkspaceSnapshot {
	t.Helper()
	s, err := SealWorkspace(WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": src}, Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func workspaceRunTest(t testing.TB, src string, l WorkspaceLimits) (*WorkspaceResult, error) {
	t.Helper()
	return RunWorkspace(context.Background(), workspaceSnapshotTest(t, src, nil), WorkspaceRunOptions{Limits: l})
}

const workspaceTestImports = `pkg main
import (io/workspace, core/result, os/cli, io/text)
fun need(r) { if !result.Ok(r) { cli.Fail(result.Code(r)) } }
`

func TestWorkspaceSnapshotIsolation(t *testing.T) {
	src := map[string]string{"main.nutria": `pkg main
import (io/text, io/workspace, helper, core/result)
fun Main(){
    let before = text.Load("in.txt")
    let count = 0
    for i := 1..5000 { count += i }
    let after = text.Load("in.txt")
    Println(helper.Value(), before, after, count)
    let _ = workspace.TryCreate("out.txt", before + after)
}
`, "helper/helper.nutria": `pkg helper
fun Value() String { return "sealed" }
`}
	root := t.TempDir()
	host := filepath.Join(root, "in.txt")
	if err := os.WriteFile(host, []byte("stable"), 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(host)
	if err != nil {
		t.Fatal(err)
	}
	data := map[string]string{"in.txt": string(raw)}
	hashes := map[string]string{}
	for k, v := range src {
		hashes[k] = workspaceHash(v)
	}
	for k, v := range data {
		hashes[k] = workspaceHash(v)
	}
	opts := WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: src, Inputs: data, ExpectedSHA256: hashes}
	s, err := SealWorkspace(opts)
	if err != nil {
		t.Fatal(err)
	}
	original, id := s.Manifest()
	if len(original) != 3 || id == "" {
		t.Fatal(original, id)
	}
	original[0].Path = "mutated"
	manifest, again := s.Manifest()
	if manifest[0].Path == "mutated" || again != id {
		t.Fatal("manifest alias")
	}
	// The live originals can change before/during the guest execution.
	src["helper/helper.nutria"] = `pkg helper\nfun Value() String { return "wrong" }`
	data["in.txt"] = "wrong"
	if err := os.WriteFile(host, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-done:
				return
			default:
				_ = os.WriteFile(host, []byte("changed"), 0600)
			}
		}
	}()
	r, err := RunWorkspace(context.Background(), s, WorkspaceRunOptions{})
	close(done)
	<-stopped
	if err != nil || r.Stdout() != "sealed stable stable 12502500\n" {
		t.Fatalf("result=%v err=%v", r, err)
	}
	if v, ok := r.File("out.txt"); !ok || v != "stablestable" {
		t.Fatal(v, ok)
	}
	a, d := r.Manifest()
	a.Files[0].SHA256 = "changed"
	againManifest, againDigest := r.Manifest()
	if againManifest.Files[0].SHA256 == "changed" || d != againDigest {
		t.Fatal("output alias")
	}
	r2, err := RunWorkspace(context.Background(), s, WorkspaceRunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, d2 := r2.Manifest()
	if d2 != d {
		t.Fatal("non-deterministic result")
	}
	if _, err = SealWorkspace(opts); err == nil {
		t.Fatal("expected digest mismatch accepted")
	}
}
func TestWorkspaceSnapshotValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options WorkspaceSnapshotOptions
	}{
		{"partial digest", WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": "pkg main"}, ExpectedSHA256: map[string]string{}}},
		{"escape", WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": "pkg main"}, Inputs: map[string]string{"../secret": "x"}}},
		{"file ancestor", WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": "pkg main"}, Inputs: map[string]string{"a": "x", "a/b": "y"}}},
		{"shared source input name", WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": "pkg main"}, Inputs: map[string]string{"main.nutria": "x"}}},
		{"byte limit", WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": "pkg main"}, MaxInputBytes: 1}},
		{"file limit", WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": "pkg main"}, Inputs: map[string]string{"x": "y"}, MaxInputFiles: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if s, err := SealWorkspace(tc.options); err == nil || s != nil {
				t.Fatalf("accepted %+v", tc.options)
			}
		})
	}
}
func TestWorkspaceMutableTree(t *testing.T) {
	src := workspaceTestImports + `fun Main(){
    need(workspace.TryMkdir("site"))
    need(workspace.TryMkdir("site/posts"))
    need(workspace.TryCreate("site/posts/Intro.html", "one"))
    need(workspace.TryWrite("site/posts/Intro.html", "two"))
    Println(result.Code(workspace.TryCreate("site/posts/intro.html", "alias")))
    Println(result.Code(workspace.TryRemove("site")))
    Println(result.Code(workspace.TryRename("site", "site/posts/loop")))
    need(workspace.TryRename("site", "web"))
    Println(result.Value(workspace.TryRead("web/posts/Intro.html")))
    Println(result.Code(workspace.TryRead("site/posts/Intro.html")))
    need(workspace.TryMkdir("temp"))
    need(workspace.TryRemove("temp"))
    need(workspace.TryMkdir("empty"))
    let ls = result.Value(workspace.TryList(""))
    Println(Len(ls))
}
`
	r, err := workspaceRunTest(t, src, WorkspaceLimits{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Stdout() != "already_exists\nnot_empty\ninvalid_move\ntwo\nnot_found\n2\n" {
		t.Fatal(r.Stdout())
	}
	m, _ := r.Manifest()
	if m.TotalFiles != 1 || m.TotalDirectories != 3 || m.TotalBytes != 3 {
		t.Fatal(m)
	}
	for i, e := range m.Files {
		if i > 0 && m.Files[i-1].Path >= e.Path {
			t.Fatal(m.Files)
		}
	}
	if payload, ok := r.File("web/posts/Intro.html"); !ok || payload != "two" {
		t.Fatal(payload, ok)
	}
}
func TestWorkspaceFatalDiscardAndLimits(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		l          WorkspaceLimits
	}{
		{"unsafe traversal", `need(workspace.TryCreate("out.txt","ok")); let _ = workspace.TryCreate("../outside","no")`, WorkspaceLimits{}},
		{"absolute", `let _ = workspace.TryCreate("/outside","no")`, WorkspaceLimits{}},
		{"device", `let _ = workspace.TryCreate("CON.txt","no")`, WorkspaceLimits{}},
		{"non ASCII", `let _ = workspace.TryCreate("é.txt","no")`, WorkspaceLimits{}},
		{"retained", `need(workspace.TryCreate("out","ab")); let _ = workspace.TryCreate("more","c")`, WorkspaceLimits{MaxBytes: 2}},
		{"cumulative churn", `need(workspace.TryCreate("out","ab")); need(workspace.TryRemove("out")); let _ = workspace.TryCreate("new","ab")`, WorkspaceLimits{MaxWrittenBytes: 3}},
		{"operation limit", `need(workspace.TryCreate("out","a")); let _ = workspace.TryRead("out")`, WorkspaceLimits{MaxOperations: 1}},
		{"file count", `need(workspace.TryCreate("out","a")); let _ = workspace.TryCreate("more","b")`, WorkspaceLimits{MaxFiles: 1}},
		{"depth", `need(workspace.TryMkdir("out")); let _ = workspace.TryMkdir("out/x")`, WorkspaceLimits{MaxDepth: 1}},
		{"host create", `let _ = text.TryCreate("out","no")`, WorkspaceLimits{}},
		{"unsealed read", `let _ = text.TryLoad("host.txt")`, WorkspaceLimits{}},
		{"explicit failure", `need(workspace.TryCreate("out","a")); cli.Fail("failed after output")`, WorkspaceLimits{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := workspaceRunTest(t, workspaceTestImports+"fun Main(){ "+tc.body+" }", tc.l)
			if err == nil || r != nil {
				t.Fatalf("result=%v err=%v", r, err)
			}
		})
	}
	for _, tc := range []struct{ src, code string }{
		{"pkg main\nimport random\nfun Main(){ Println(random.SystemSeed()) }", token.InvalidRandom},
		{"pkg main\nimport datetime\nfun Main(){ Println(datetime.Now()) }", token.ClockDenied},
		{"pkg main\nimport os/env\nfun Main(){ let _ = env.Lookup(\"HOME\") }", token.InvalidEnvLookup},
		{"pkg main\nimport net/http\nfun Main(){ let _ = http.TryGetJSON(\"https://example.org/\") }", token.NetworkDenied},
	} {
		r, err := RunWorkspace(context.Background(), workspaceSnapshotTest(t, tc.src, nil), WorkspaceRunOptions{})
		var diagnostic *token.Diagnostic
		if !errors.As(err, &diagnostic) || r != nil || diagnostic.Code != tc.code {
			t.Fatal("unexpected live-authority result", tc.src, err)
		}
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if r, err := RunWorkspace(cancelled, workspaceSnapshotTest(t, "pkg main\nfun Main() {}", nil), WorkspaceRunOptions{}); err != context.Canceled || r != nil {
		t.Fatal(r, err)
	}
	ctx, cancel2 := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel2()
	r, err := RunWorkspace(ctx, workspaceSnapshotTest(t, "pkg main\nfun Main(){for true {}}", nil), WorkspaceRunOptions{MaxSteps: MaxRunSteps})
	if err == nil || r != nil {
		t.Fatal("cancelled result", r, err)
	}
}
func TestWorkspaceExactStepBoundary(t *testing.T) {
	s := workspaceSnapshotTest(t, workspaceTestImports+`fun Main(){need(workspace.TryCreate("out", "hello")); Println(result.Value(workspace.TryRead("out")))}`, nil)
	r, err := RunWorkspace(context.Background(), s, WorkspaceRunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := r.Manifest()
	good, err := RunWorkspace(context.Background(), s, WorkspaceRunOptions{MaxSteps: m.Steps})
	if err != nil || good.Stdout() != r.Stdout() {
		t.Fatal(good, err)
	}
	if bad, err := RunWorkspace(context.Background(), s, WorkspaceRunOptions{MaxSteps: m.Steps - 1}); err == nil || bad != nil {
		t.Fatal(bad, err)
	}
	if v, _ := r.File("out"); fmt.Sprintf("%x", sha256.Sum256([]byte(v))) != m.Files[0].SHA256 {
		t.Fatal(m)
	}
	if m.TotalFiles != 1 {
		t.Fatal(m.TotalFiles)
	}
}

func TestWorkspaceConcurrentRunIsolation(t *testing.T) {
	s := workspaceSnapshotTest(t, workspaceTestImports+`fun Main(){ need(workspace.TryCreate("out",cli.Args()[0])) }`, nil)
	var wg sync.WaitGroup
	for _, arg := range []string{"alpha", "beta", "gamma"} {
		wg.Add(1)
		go func(value string) {
			defer wg.Done()
			r, err := RunWorkspace(context.Background(), s, WorkspaceRunOptions{Args: []string{value}})
			if err != nil {
				t.Error(err)
				return
			}
			if v, ok := r.File("out"); !ok || v != value {
				t.Errorf("cross-run leak: %q != %q", v, value)
			}
		}(arg)
	}
	wg.Wait()
}

func TestWorkspaceOutputDoesNotShadowInput(t *testing.T) {
	snapshot := workspaceSnapshotTest(t, workspaceTestImports+`fun Main(){ need(workspace.TryCreate("same.txt", "output")); Println(text.Load("same.txt")); Println(result.Value(workspace.TryRead("same.txt"))) }`, map[string]string{"same.txt": "input"})
	r, err := RunWorkspace(context.Background(), snapshot, WorkspaceRunOptions{})
	if err != nil || r.Stdout() != "input\noutput\n" {
		t.Fatal(r, err)
	}
}
