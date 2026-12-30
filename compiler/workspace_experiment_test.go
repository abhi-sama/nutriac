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
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"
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

// Full-file sealing makes the length known before any guest read allocates.
func TestWorkspaceSealedReadMetering(t *testing.T) {
	const src = `pkg main
import io/text
fun Main(){
    for i := 1..5 { let _ = text.Load("input.txt") }
}`
	run := func(content string, budget int) (*WorkspaceResult, error) {
		return RunWorkspace(context.Background(), workspaceSnapshotTest(t, src, map[string]string{"input.txt": content}), WorkspaceRunOptions{MaxSteps: budget})
	}
	small, err := run("x", MaxRunSteps)
	if err != nil {
		t.Fatal(err)
	}
	largeInput := strings.Repeat("x", sourceLimit)
	large, err := run(largeInput, MaxRunSteps)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := small.Manifest()
	b, _ := large.Manifest()
	t.Logf("five reads: one byte %d steps, 1 MiB %d steps", a.Steps, b.Steps)
	if b.Steps-a.Steps != 5*(workspaceUnits(sourceLimit)-workspaceUnits(1)) {
		t.Fatalf("read byte charge mismatch: %d vs %d", a.Steps, b.Steps)
	}
	if ok, err := run(largeInput, b.Steps); err != nil || ok == nil {
		t.Fatalf("exact budget: %v", err)
	}
	bad, err := run(largeInput, b.Steps-1)
	var d *token.Diagnostic
	if bad != nil || !errors.As(err, &d) || d.Code != token.EmbeddedStepLimit {
		t.Fatalf("one-less budget: %v %v", bad, err)
	}
}

// Go map assignment can replace an existing string key with the supplied
// string header. A short slice of a large backing allocation must never
// become the retained key after TryWrite.
func TestWorkspaceWriteDetachesExistingPath(t *testing.T) {
	limits, err := workspaceLimits(WorkspaceLimits{})
	if err != nil {
		t.Fatal(err)
	}
	w := &workspaceRun{limits: limits, nodes: map[string]workspaceNode{}, aliases: map[string]string{}}
	m := &machine{}
	m.virtual = w
	for i := 0; i < 6; i++ {
		filename := fmt.Sprintf("Out%d.txt", i)
		backing := filename + strings.Repeat("x", sourceLimit-len(filename))
		short := backing[:len(filename)]
		for _, op := range []string{"TryCreate", "TryWrite"} {
			m.workspaceOperation(token.Pos{}, op, []any{short, "ok"})
			for key := range w.nodes {
				if key == filename && unsafe.StringData(key) == unsafe.StringData(short) {
					t.Fatalf("%s retained original 1 MiB filename backing", op)
				}
			}
			if key := w.aliases[strings.ToLower(filename)]; unsafe.StringData(key) == unsafe.StringData(short) {
				t.Fatalf("%s retained original filename in alias table", op)
			}
		}
		if w.nodes[filename].text != "ok" {
			t.Fatal("unexpected output", filename)
		}
	}
	if w.retained != 12 || w.files != 6 {
		t.Fatalf("unexpected tree after writes: %+v", w)
	}
}

func TestWorkspaceSnapshotPackagePathDetached(t *testing.T) {
	backing := "helper/helper.nutria" + strings.Repeat("x", sourceLimit-len("helper/helper.nutria"))
	name := backing[:len("helper/helper.nutria")]
	s, err := SealWorkspace(WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": "pkg main", name: "pkg helper"}})
	if err != nil {
		t.Fatal(err)
	}
	for key := range s.packages {
		if key == "helper" && unsafe.StringData(key) == unsafe.StringData(name) {
			t.Fatal("snapshot retained caller's large package path backing")
		}
	}
}

func TestWorkspaceOtherSealedReadersMetered(t *testing.T) {
	for _, tc := range []struct{ name, body, small, large string }{
		{"TryLoad", `let _ = text.TryLoad("in")`, "x", strings.Repeat("x", sourceLimit)},
		{"JSON", `let _ = json.TryLoad("in")`, "0", "0" + strings.Repeat(" ", sourceLimit-1)},
		{"Lines", `for line := text.Lines("in") { break }`, "x\n", "x\n" + strings.Repeat("x\n", (sourceLimit-2)/2)},
		{"TryLines", `for line := text.TryLines("in") { break }`, "x\n", "x\n" + strings.Repeat("x\n", (sourceLimit-2)/2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "pkg main\nimport (io/text, enc/json)\nfun Main(){ " + tc.body + " }"
			run := func(v string, budget int) (*WorkspaceResult, error) {
				return RunWorkspace(context.Background(), workspaceSnapshotTest(t, src, map[string]string{"in": v}), WorkspaceRunOptions{MaxSteps: budget})
			}
			small, err := run(tc.small, MaxRunSteps)
			if err != nil {
				t.Fatal(err)
			}
			a, _ := small.Manifest()
			large, err := run(tc.large, MaxRunSteps)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := large.Manifest()
			if b.Steps-a.Steps < workspaceUnits(len(tc.large))-workspaceUnits(len(tc.small)) {
				t.Fatalf("unmetered read: %d vs %d", a.Steps, b.Steps)
			}
			bad, err := run(tc.large, a.Steps)
			var d *token.Diagnostic
			if bad != nil || !errors.As(err, &d) || d.Code != token.EmbeddedStepLimit {
				t.Fatalf("byte charge not fatal: %v %v", bad, err)
			}
		})
	}
}

// The root replacement may be the guest's exact substring, even when no
// suffix needs concatenation. The final tree insertion must detach it.
func TestWorkspaceRenameDetachesPath(t *testing.T) {
	limits, err := workspaceLimits(WorkspaceLimits{})
	if err != nil {
		t.Fatal(err)
	}
	w := &workspaceRun{limits: limits, nodes: map[string]workspaceNode{}, aliases: map[string]string{}}
	w.add("old", workspaceNode{dir: true})
	w.add("old/a.txt", workspaceNode{text: "a"})
	m := &machine{}
	filename := "New"
	backing := filename + strings.Repeat("x", sourceLimit-len(filename))
	next := backing[:len(filename)]
	if got := w.rename(m, token.Pos{}, "old", next); got != true {
		t.Fatal(got)
	}
	if len(w.nodes) != 2 || !w.nodes["New"].dir || w.nodes["New/a.txt"].text != "a" {
		t.Fatal(w.nodes)
	}
	for key := range w.nodes {
		if unsafe.StringData(key) == unsafe.StringData(next) {
			t.Fatal("rename retained large backing")
		}
		if unsafe.StringData(w.aliases[strings.ToLower(key)]) == unsafe.StringData(next) {
			t.Fatal("alias retained large backing")
		}
	}
	if w.occupied("old") || w.occupied("old/a.txt") {
		t.Fatal("old aliases retained")
	}
}

func BenchmarkWorkspaceRenameTree(b *testing.B) {
	limits, err := workspaceLimits(WorkspaceLimits{})
	if err != nil {
		b.Fatal(err)
	}
	w := &workspaceRun{limits: limits, nodes: map[string]workspaceNode{}, aliases: map[string]string{}}
	w.add("left", workspaceNode{dir: true})
	for i := 0; i < 100; i++ {
		w.add(fmt.Sprintf("left/file-%03d.txt", i), workspaceNode{text: "x"})
	}
	m := &machine{}
	old, next := "left", "next"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.steps = 0
		if got := w.rename(m, token.Pos{}, old, next); got != true {
			b.Fatal(got)
		}
		old, next = next, old
	}
	b.ReportMetric(float64(m.steps), "steps/op")
	if len(w.nodes) != 101 || w.nodes[old+"/file-099.txt"].text != "x" {
		b.Fatal("rename changed tree")
	}
}

// The suffix length is counted without the synthetic basename used for
// portable filename validation.
func TestWorkspacePublicationExtensionLimit(t *testing.T) {
	for _, size := range []int{2, 31, 32, 33} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ext := "." + strings.Repeat("x", size-1)
			src := workspaceTestImports + fmt.Sprintf(`fun Main(){ need(workspace.TryCreate(%q,"ok")) }`, "file"+ext)
			r, err := workspaceRunTest(t, src, WorkspaceLimits{})
			if err != nil {
				t.Fatal(err)
			}
			m, digest := r.Manifest()
			request := WorkspacePublicationRequest{Manifest: m, ManifestSHA256: digest, Destination: "/trusted/dist", ParentIdentity: "dev:ino"}
			policy := WorkspacePublicationPolicy{Destination: request.Destination, MaxFiles: 1, MaxBytes: 2, MaxDirectories: 0, Extensions: []string{ext}}
			err = policy.Approve(context.Background(), request)
			if (err == nil) != (size <= 32) {
				t.Fatalf("suffix length %d: %v", size, err)
			}
		})
	}
}

// A fatal step-budget failure must precede the payload scan. Invalid UTF-8
// makes the order observable without relying on timing or allocation noise.
func TestWorkspaceWriteReservesBeforeUTF8(t *testing.T) {
	for _, op := range []string{"TryCreate", "TryWrite"} {
		t.Run(op, func(t *testing.T) {
			limits, err := workspaceLimits(WorkspaceLimits{})
			if err != nil {
				t.Fatal(err)
			}
			w := &workspaceRun{limits: limits, nodes: map[string]workspaceNode{}, aliases: map[string]string{}}
			if op == "TryWrite" {
				w.add("file", workspaceNode{text: "ok"})
				w.files = 1
				w.retained = 2
			}
			m := &machine{steps: DefaultRunSteps - 1}
			m.virtual = w
			invalid := strings.Repeat("a", sourceLimit-1) + "\xff"
			func() { defer m.captureDiagnostic(&err); m.workspaceOperation(token.Pos{}, op, []any{"file", invalid}) }()
			var d *token.Diagnostic
			if !errors.As(err, &d) || d.Code != token.StepLimit {
				t.Fatalf("budget must precede scan, got %v", err)
			}
			if w.written != 0 || w.operations != 0 {
				t.Fatalf("charged or mutated after failed admission: %+v", w)
			}
			if op == "TryWrite" && w.nodes["file"].text != "ok" {
				t.Fatal("original content changed")
			}
			if op == "TryCreate" && len(w.nodes) != 0 {
				t.Fatal("created despite failed admission")
			}
		})
	}
}

func TestWorkspaceListMetersUnrelatedPaths(t *testing.T) {
	run := func(unrelated string, budget int) (int, error) {
		limits, err := workspaceLimits(WorkspaceLimits{})
		if err != nil {
			t.Fatal(err)
		}
		w := &workspaceRun{limits: limits, nodes: map[string]workspaceNode{}, aliases: map[string]string{}}
		w.add("empty", workspaceNode{dir: true})
		w.add(unrelated, workspaceNode{text: "x"})
		m := &machine{stepBudgetDelta: budget - DefaultRunSteps}
		m.virtual = w
		func() {
			defer m.captureDiagnostic(&err)
			r := m.workspaceOperation(token.Pos{}, "TryList", []any{"empty"}).(inputResult)
			if r.failure != nil || r.value.(*list).length() != 0 {
				t.Fatal("expected empty list", r)
			}
		}()
		return m.steps, err
	}
	small, err := run("x", MaxRunSteps)
	if err != nil {
		t.Fatal(err)
	}
	path := strings.Repeat("x", 255)
	large, err := run(path, MaxRunSteps)
	if err != nil {
		t.Fatal(err)
	}
	if large-small != workspaceUnits(len(path))-workspaceUnits(1) {
		t.Fatalf("unrelated path scan unmetered: %d vs %d", small, large)
	}
	if exact, err := run(path, large); err != nil || exact != large {
		t.Fatalf("exact budget %d %v", exact, err)
	}
	_, err = run(path, large-1)
	var d *token.Diagnostic
	if !errors.As(err, &d) || d.Code != token.StepLimit {
		t.Fatalf("one-less budget: %v", err)
	}
}

// Rename and empty-directory removal must meter paths they inspect even when
// those paths are not part of the subtree. The exact budget is independent of
// map order and a failed scan cannot modify the tree.
func TestWorkspacePrefixScanMetering(t *testing.T) {
	for _, op := range []string{"TryRename", "TryRemove"} {
		t.Run(op, func(t *testing.T) {
			run := func(unrelated string, budget int) (int, error) {
				limits, err := workspaceLimits(WorkspaceLimits{})
				if err != nil {
					t.Fatal(err)
				}
				w := &workspaceRun{limits: limits, nodes: map[string]workspaceNode{}, aliases: map[string]string{}, dirs: 1, files: 1, retained: 1}
				w.add("empty", workspaceNode{dir: true})
				w.add(unrelated, workspaceNode{text: "x"})
				m := &machine{stepBudgetDelta: budget - DefaultRunSteps}
				m.virtual = w
				args := []any{"empty"}
				if op == "TryRename" {
					args = append(args, "next")
				}
				func() {
					defer m.captureDiagnostic(&err)
					r := m.workspaceOperation(token.Pos{}, op, args).(inputResult)
					if r.failure != nil || r.value != true {
						t.Fatal(r)
					}
				}()
				if err != nil && (!w.nodes["empty"].dir || len(w.nodes) != 2 || w.occupied("next")) {
					t.Fatal("scan admission mutated tree")
				}
				return m.steps, err
			}
			small, err := run("x", MaxRunSteps)
			if err != nil {
				t.Fatal(err)
			}
			long := strings.Repeat("x", 255)
			large, err := run(long, MaxRunSteps)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := large-small, workspaceUnits(len(long))-workspaceUnits(1); got != want {
				t.Fatalf("scan byte charge %d, want %d", got, want)
			}
			if exact, err := run(long, large); err != nil || exact != large {
				t.Fatal(exact, err)
			}
			_, err = run(long, large-1)
			var d *token.Diagnostic
			if !errors.As(err, &d) || d.Code != token.StepLimit {
				t.Fatalf("one-less budget: %v", err)
			}
		})
	}
}
