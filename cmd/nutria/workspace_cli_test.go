//go:build nutria_experimental_workspace && (darwin || linux)

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/compiler"
	"golang.org/x/sys/unix"
)

const cliWorkspaceSource = `pkg main
import (io/workspace, io/text, core/result, os/cli)
fun Main() {
    let data = text.Load("data/message.txt")
    if !result.Ok(workspace.TryMkdir("site")) { cli.Fail("mkdir") }
    if !result.Ok(workspace.TryCreate("site/index.html", data)) { cli.Fail("create") }
    Println("rendered")
}`

type workspaceCLIFixture struct {
	root, control, manifest, destination string
}

func workspaceCLITestDir(t testing.TB) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func workspaceCLIWrite(t testing.TB, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
func makeWorkspaceCLIFixture(t testing.TB) workspaceCLIFixture {
	t.Helper()
	root, control := workspaceCLITestDir(t), workspaceCLITestDir(t)
	workspaceCLIWrite(t, root, "main.nutria", cliWorkspaceSource)
	workspaceCLIWrite(t, root, "data/message.txt", "hello Nutria")
	workspaceCLIWrite(t, control, "manifest.json", `{"version":1,"entry":"main.nutria","sources":["main.nutria"],"inputs":["data/message.txt"]}`)
	return workspaceCLIFixture{root, control, filepath.Join(control, "manifest.json"), filepath.Join(control, "dist")}
}
func (f workspaceCLIFixture) args(extra ...string) []string {
	return append([]string{"workspace", "--root", f.root, "--manifest", f.manifest}, extra...)
}

type workspaceCLIResult struct {
	Manifest  compiler.WorkspaceManifest `json:"manifest"`
	Digest    string                     `json:"manifest_sha256"`
	Published bool                       `json:"published"`
	Stdout    string                     `json:"stdout"`
}

func workspaceCLIExecute(t testing.TB, args []string, input string, wantCode int) (workspaceCLIResult, string) {
	t.Helper()
	var out, errout bytes.Buffer
	code := runCLIWithInput(args, strings.NewReader(input), &out, &errout)
	if code != wantCode {
		t.Fatalf("exit %d want %d: %s / %s", code, wantCode, out.String(), errout.String())
	}
	var r workspaceCLIResult
	if code == 0 {
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatalf("result JSON: %v (%s)", err, out.String())
		}
	} else if out.Len() != 0 {
		t.Fatalf("failed run exposed stdout: %q", out.String())
	}
	return r, errout.String()
}
func noWorkspaceCLIDestination(t testing.TB, f workspaceCLIFixture) {
	t.Helper()
	if _, err := os.Lstat(f.destination); !os.IsNotExist(err) {
		t.Fatalf("destination exists or inaccessible: %v", err)
	}
	entries, err := os.ReadDir(f.control)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".nutria-workspace-") {
			t.Fatal("staging leaked", e.Name())
		}
	}
}
func TestWorkspaceCLIPreviewAndApproval(t *testing.T) {
	f := makeWorkspaceCLIFixture(t)
	preview, _ := workspaceCLIExecute(t, f.args(), "", 0)
	if preview.Published || preview.Manifest.TotalFiles != 1 || preview.Manifest.TotalDirectories != 1 || preview.Stdout != "rendered\n" || !workspaceDigest(preview.Digest) {
		t.Fatalf("bad preview: %+v", preview)
	}
	noWorkspaceCLIDestination(t, f)
	_, prompt := workspaceCLIExecute(t, f.args("--destination", f.destination, "--approve"), "no\n", 1)
	if !strings.Contains(prompt, preview.Digest) || !strings.Contains(prompt, f.destination) || !strings.Contains(prompt, "ParentIdentity") {
		t.Fatal("approval missing revision or destination", prompt)
	}
	noWorkspaceCLIDestination(t, f)
	workspaceCLIExecute(t, f.args("--destination", f.destination, "--approve"), strings.Repeat("x", 200)+"\n", 1)
	noWorkspaceCLIDestination(t, f)
	published, _ := workspaceCLIExecute(t, f.args("--destination", f.destination, "--approve"), preview.Digest+"\n", 0)
	if !published.Published || published.Digest != preview.Digest {
		t.Fatal("publication differs from preview")
	}
	data, err := os.ReadFile(filepath.Join(f.destination, "site/index.html"))
	if err != nil || string(data) != "hello Nutria" {
		t.Fatalf("published bytes %q: %v", data, err)
	}
	workspaceCLIExecute(t, f.args("--destination", f.destination, "--approve"), preview.Digest+"\n", 1)
	data, err = os.ReadFile(filepath.Join(f.destination, "site/index.html"))
	if err != nil || string(data) != "hello Nutria" {
		t.Fatal("existing file changed")
	}
}
func TestWorkspaceCLIPolicyAndFatalDiscard(t *testing.T) {
	f := makeWorkspaceCLIFixture(t)
	policy := filepath.Join(f.control, "policy.json")
	policyBody := func(ext string) string {
		return fmt.Sprintf(`{"version":1,"destination":%q,"max_files":1,"max_bytes":100,"max_directories":1,"extensions":[%q]}`, f.destination, ext)
	}
	workspaceCLIWrite(t, f.control, "policy.json", policyBody(".txt"))
	workspaceCLIExecute(t, f.args("--destination", f.destination, "--policy", policy), "", 1)
	noWorkspaceCLIDestination(t, f)
	workspaceCLIWrite(t, f.control, "policy.json", policyBody(".html"))
	workspaceCLIWrite(t, f.root, "main.nutria", strings.Replace(cliWorkspaceSource, `Println("rendered")`, `cli.Fail("bad")`, 1))
	workspaceCLIExecute(t, f.args("--destination", f.destination, "--policy", policy), "", 1)
	noWorkspaceCLIDestination(t, f)
	workspaceCLIWrite(t, f.root, "main.nutria", cliWorkspaceSource)
	workspaceCLIExecute(t, f.args("--destination", f.destination, "--policy", policy, "--max-steps", "1"), "", 1)
	noWorkspaceCLIDestination(t, f)
	r, _ := workspaceCLIExecute(t, f.args("--destination", f.destination, "--policy", policy), "", 0)
	if !r.Published {
		t.Fatal("policy did not publish")
	}
}
func TestWorkspaceCLIExactInputAndDigests(t *testing.T) {
	f := makeWorkspaceCLIFixture(t)
	manifest := fmt.Sprintf(`{"version":1,"entry":"main.nutria","sources":["main.nutria"],"inputs":["data/message.txt"],"expected_sha256":{"main.nutria":"%x","data/message.txt":"%x"}}`, sha256.Sum256([]byte(cliWorkspaceSource)), sha256.Sum256([]byte("hello Nutria")))
	workspaceCLIWrite(t, f.control, "manifest.json", manifest)
	workspaceCLIExecute(t, f.args(), "", 0)
	workspaceCLIWrite(t, f.root, "data/message.txt", "changed")
	_, errout := workspaceCLIExecute(t, f.args(), "", 2)
	if !strings.Contains(errout, "digest mismatch") {
		t.Fatal(errout)
	}
	workspaceCLIWrite(t, f.root, "data/message.txt", "hello Nutria")
	input, err := parseWorkspaceInput([]byte(manifest))
	if err != nil {
		t.Fatal(err)
	}
	s, err := acquireWorkspace(context.Background(), f.root, input)
	if err != nil {
		t.Fatal(err)
	}
	workspaceCLIWrite(t, f.root, "data/message.txt", "host changed after sealing")
	r, err := compiler.RunWorkspace(context.Background(), s, compiler.WorkspaceRunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if text, ok := r.File("site/index.html"); !ok || text != "hello Nutria" {
		t.Fatal("guest saw live host changes")
	}
}
func TestWorkspaceCLIRejectsUnsafeAcquisition(t *testing.T) {
	for _, kind := range []string{"file-symlink", "parent-symlink", "root-symlink", "hardlink", "fifo", "oversize"} {
		t.Run(kind, func(t *testing.T) {
			f := makeWorkspaceCLIFixture(t)
			other := workspaceCLITestDir(t)
			workspaceCLIWrite(t, other, "message.txt", "external")
			file := filepath.Join(f.root, "data/message.txt")
			var err error
			switch kind {
			case "file-symlink":
				err = os.Remove(file)
				if err == nil {
					err = os.Symlink(filepath.Join(other, "message.txt"), file)
				}
			case "parent-symlink":
				err = os.RemoveAll(filepath.Join(f.root, "data"))
				if err == nil {
					err = os.Symlink(other, filepath.Join(f.root, "data"))
				}
			case "root-symlink":
				link := filepath.Join(f.control, "alias")
				err = os.Symlink(f.root, link)
				f.root = link
			case "hardlink":
				err = os.Remove(file)
				if err == nil {
					err = os.Link(filepath.Join(other, "message.txt"), file)
				}
			case "fifo":
				err = os.Remove(file)
				if err == nil {
					err = unix.Mkfifo(file, 0600)
				}
			case "oversize":
				workspaceCLIWrite(t, f.root, "data/message.txt", strings.Repeat("x", (1<<20)+1))
			}
			if err != nil {
				t.Fatal(err)
			}
			workspaceCLIExecute(t, f.args(), "", 2)
			noWorkspaceCLIDestination(t, f)
		})
	}
}
func TestWorkspaceCLIStrictConfiguration(t *testing.T) {
	f := makeWorkspaceCLIFixture(t)
	for _, args := range [][]string{
		{"--root", f.root}, {"--destination", f.destination}, {"--approve"}, {"--allow-read", "x"},
		{"--max-steps", "0"}, {"--max-steps", "-1"}, {"--max-steps", "0x10"}, {"not-separated"},
		{"--approve", "--approve"}, {"--policy", "x", "--approve", "--destination", f.destination},
	} {
		workspaceCLIExecute(t, f.args(args...), "", 2)
	}
	for _, manifest := range []string{
		`{"version":1,"version":1,"entry":"main.nutria","sources":["main.nutria"]}`,
		`{"version":1,"entry":"main.nutria","sources":["main.nutria"],"inputs":["../outside"]}`,
		`{"version":1,"entry":"main.nutria","sources":["main.nutria"],"inputs":["/etc/passwd"]}`,
		`{"version":1,"entry":"main.nutria","sources":["main.nutria"],"inputs":["main.nutria"]}`,
		`{"version":1,"entry":"main.nutria","sources":["main.nutria"],"inputs":["data","data/message.txt"]}`,
		`{"version":1,"entry":"main.nutria","sources":["main.nutria"],"expected_sha256":{}}`,
		`{"version":1,"entry":"main.nutria","sources":["main.nutria"],"inputs":["\ud800"]}`,
		`{"version":1,"entry":"main.nutria","sources":["main.nutria"],"allow_network":true}`,
	} {
		workspaceCLIWrite(t, f.control, "manifest.json", manifest)
		workspaceCLIExecute(t, f.args(), "", 2)
	}
	for _, policy := range []string{
		`{"version":1,"destination":"/dist","max_files":1,"max_bytes":20,"extensions":[".html"]}`,
		`{"version":1,"destination":"/dist","max_files":1,"max_bytes":20,"max_directories":null,"extensions":[".html"]}`,
		`{"version":1,"destination":"/dist","max_files":1,"max_bytes":20,"max_directories":0,"extensions":[".html"],"max_files":2}`,
	} {
		if _, err := parseWorkspacePolicy([]byte(policy)); err == nil {
			t.Fatal("accepted invalid policy", policy)
		}
	}
	noWorkspaceCLIDestination(t, f)
}
func TestWorkspaceCLICancelled(t *testing.T) {
	f := makeWorkspaceCLIFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errout bytes.Buffer
	if code := runWorkspaceCLIContext(ctx, f.args()[1:], strings.NewReader(""), &out, &errout); code == 0 || out.Len() != 0 {
		t.Fatal("cancelled run exposed output")
	}
	noWorkspaceCLIDestination(t, f)
}
