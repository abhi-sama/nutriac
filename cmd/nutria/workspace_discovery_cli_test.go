//go:build nutria_experimental_workspace && (darwin || linux)

package main

import (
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

const cliDiscoveryMain = `pkg main
import (io/workspace, io/text)
fun Main(){for name := workspace.ListInputs("content"){Println(name)}}`

func discoveryFixture(t testing.TB, src string) (workspaceCLIFixture, workspaceCLIInput) {
	t.Helper()
	f := makeWorkspaceCLIFixture(t)
	workspaceCLIWrite(t, f.root, "main.nutria", src)
	workspaceCLIWrite(t, f.root, "content/z.md", "z")
	workspaceCLIWrite(t, f.root, "content/a.md", "a")
	workspaceCLIWrite(t, f.root, "content/ignore.txt", "ignore")
	p := workspaceCLIInput{entry: "main.nutria", sources: []string{"main.nutria"}, discovery: []workspaceDiscoveryRule{{directory: "content", pattern: "*.md"}}}
	return f, p
}
func writeDiscoveryManifest(t testing.TB, f workspaceCLIFixture, extra string) {
	t.Helper()
	workspaceCLIWrite(t, f.control, "manifest.json", `{"version":1,"entry":"main.nutria","sources":["main.nutria"],`+extra+`}`)
}
func TestWorkspaceCLIDiscoveryListingAndReadGrant(t *testing.T) {
	f, _ := discoveryFixture(t, cliDiscoveryMain)
	writeDiscoveryManifest(t, f, `"discover":[{"directory":"content","pattern":"*.md"}]`)
	r, _ := workspaceCLIExecute(t, f.args(), "", 0)
	if r.Stdout != "content/a.md\ncontent/z.md\n" {
		t.Fatal(r.Stdout)
	}
	workspaceCLIWrite(t, f.root, "content/b.md", "b")
	r, _ = workspaceCLIExecute(t, f.args(), "", 0)
	if r.Stdout != "content/a.md\ncontent/b.md\ncontent/z.md\n" {
		t.Fatal("new post not discovered", r.Stdout)
	}
	workspaceCLIWrite(t, f.root, "main.nutria", strings.Replace(cliDiscoveryMain, "Println(name)", "Println(text.Load(name))", 1))
	workspaceCLIExecute(t, f.args(), "", 1)
	writeDiscoveryManifest(t, f, `"discover":[{"directory":"content","pattern":"*.md","read":true}]`)
	r, _ = workspaceCLIExecute(t, f.args(), "", 0)
	if r.Stdout != "a\nb\nz\n" {
		t.Fatal(r.Stdout)
	}
	// Adding explicit input grants does not grant other matches.
	writeDiscoveryManifest(t, f, `"inputs":["content/a.md"],"discover":[{"directory":"content","pattern":"*.md"}]`)
	workspaceCLIExecute(t, f.args(), "", 1)
}
func TestWorkspaceCLIDiscoverySnapshotDoesNotSeeHostChanges(t *testing.T) {
	f, p := discoveryFixture(t, strings.Replace(cliDiscoveryMain, "Println(name)", "Println(text.Load(name))", 1))
	p.discovery[0].read = true
	s, err := acquireWorkspace(context.Background(), f.root, p)
	if err != nil {
		t.Fatal(err)
	}
	workspaceCLIWrite(t, f.root, "content/a.md", "changed")
	workspaceCLIWrite(t, f.root, "content/new.md", "new")
	r, err := compiler.RunWorkspace(context.Background(), s, compiler.WorkspaceRunOptions{})
	if err != nil || r.Stdout() != "a\nz\n" {
		t.Fatal(r, err)
	}
}
func TestWorkspaceCLIDiscoveryRejectsUnsafeSelection(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "fifo", "directory", "parent-link", "missing"} {
		t.Run(kind, func(t *testing.T) {
			f, _ := discoveryFixture(t, cliDiscoveryMain)
			name := filepath.Join(f.root, "content", "bad.md")
			var err error
			switch kind {
			case "symlink":
				err = os.Symlink(filepath.Join(f.root, "content", "a.md"), name)
			case "hardlink":
				err = os.Link(filepath.Join(f.root, "content", "a.md"), name)
			case "fifo":
				err = unix.Mkfifo(name, 0600)
			case "directory":
				err = os.Mkdir(name, 0700)
			case "parent-link":
				err = os.Rename(filepath.Join(f.root, "content"), filepath.Join(f.root, "real"))
				if err == nil {
					err = os.Symlink(filepath.Join(f.root, "real"), filepath.Join(f.root, "content"))
				}
			case "missing":
				err = os.RemoveAll(filepath.Join(f.root, "content"))
			}
			if err != nil {
				t.Fatal(err)
			}
			writeDiscoveryManifest(t, f, `"discover":[{"directory":"content","pattern":"*.md"}]`)
			workspaceCLIExecute(t, f.args(), "", 2)
			noWorkspaceCLIDestination(t, f)
		})
	}
}
func TestWorkspaceCLIDiscoveryEmptyAndBounds(t *testing.T) {
	f, p := discoveryFixture(t, cliDiscoveryMain)
	p.discovery[0].pattern = "*.none"
	s, err := acquireWorkspace(context.Background(), f.root, p)
	if err != nil {
		t.Fatal(err)
	}
	r, err := compiler.RunWorkspace(context.Background(), s, compiler.WorkspaceRunOptions{})
	if err != nil || r.Stdout() != "" {
		t.Fatal(r, err)
	}
	fd, err := openWorkspaceRoot(f.root)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	p.discovery[0].pattern = "*.md"
	count := maxWorkspaceDirectoryScan
	if _, err := collectWorkspaceListing(context.Background(), fd, p.discovery[0], &count, 10); err == nil {
		t.Fatal("scan cap not enforced")
	}
	// Nonmatching names consume the same scan budget. This fixture has three
	// immediate entries; exact exhaustion succeeds only when the next read is EOF.
	p.discovery[0].pattern = "*.none"
	count = maxWorkspaceDirectoryScan - 3
	if got, err := collectWorkspaceListing(context.Background(), fd, p.discovery[0], &count, 10); err != nil || len(got) != 0 || count != maxWorkspaceDirectoryScan {
		t.Fatal("exact nonmatching scan", got, count, err)
	}
	count = maxWorkspaceDirectoryScan - 2
	if _, err := collectWorkspaceListing(context.Background(), fd, p.discovery[0], &count, 10); err == nil {
		t.Fatal("nonmatching names bypassed scan budget")
	}
	p.discovery[0].pattern = "*.md"
	count = 0
	if _, err := collectWorkspaceListing(context.Background(), fd, p.discovery[0], &count, 1); err == nil {
		t.Fatal("listing cap not enforced")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := collectWorkspaceListing(ctx, fd, p.discovery[0], &count, 10); err == nil {
		t.Fatal("cancelled discovery proceeded")
	}
}
func TestWorkspaceCLIDiscoveryPins(t *testing.T) {
	f, p := discoveryFixture(t, cliDiscoveryMain)
	p.discovery[0].read = true
	p.expected = map[string]string{}
	for _, n := range []string{"main.nutria", "content/a.md", "content/z.md"} {
		raw, err := os.ReadFile(filepath.Join(f.root, n))
		if err != nil {
			t.Fatal(err)
		}
		p.expected[n] = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	raw, _ := json.Marshal([]string{"content/a.md", "content/z.md"})
	p.expectedListings = map[string]string{"content": fmt.Sprintf("%x", sha256.Sum256(raw))}
	if _, err := acquireWorkspace(context.Background(), f.root, p); err != nil {
		t.Fatal(err)
	}
	workspaceCLIWrite(t, f.root, "content/new.md", "new")
	if _, err := acquireWorkspace(context.Background(), f.root, p); err == nil || !strings.Contains(err.Error(), "listing digest mismatch") {
		t.Fatal(err)
	}
}
func TestWorkspaceCLIDiscoveryMalformedRules(t *testing.T) {
	f, _ := discoveryFixture(t, cliDiscoveryMain)
	for _, rule := range []string{
		`{"directory":"../content","pattern":"*.md"}`,
		`{"directory":"/content","pattern":"*.md"}`,
		`{"directory":"content","pattern":"sub/*.md"}`,
		`{"directory":"content","pattern":"["}`,
		`{"directory":"content","pattern":"*.md","read":null}`,
		`{"directory":"content","pattern":"*.md","read":true,"read":false}`,
		`{"directory":"content","pattern":"*.md","recurse":true}`,
		`{"directory":"content","pattern":"*.md"},{"directory":"content","pattern":"*.txt"}`,
	} {
		workspaceCLIWrite(t, f.control, "manifest.json", `{"version":1,"entry":"main.nutria","sources":["main.nutria"],"discover":[`+rule+`]}`)
		workspaceCLIExecute(t, f.args(), "", 2)
	}
}
