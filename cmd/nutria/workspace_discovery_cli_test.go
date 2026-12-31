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

func TestWorkspaceCLIDiscoverySourceDataIdentity(t *testing.T) {
	// Portable identity-level regression even on case-sensitive Linux CI.
	roles := workspaceAcquisitionRoles{}
	id := workspaceFileIdentity{1, 42}
	if err := roles.check(id, "content/PAGE.nutria", true); err != nil {
		t.Fatal(err)
	}
	if err := roles.check(id, "content/page.nutria", false); err == nil {
		t.Fatal("source/data inode alias accepted")
	}
	if err := roles.check(workspaceFileIdentity{1, 43}, "content/page.nutria", false); err != nil {
		t.Fatal("distinct files confused", err)
	}
	if err := roles.check(workspaceFileIdentity{2, 42}, "other/page.nutria", false); err != nil {
		t.Fatal("device identity ignored", err)
	}
	// Actual host acquisition witness, where the volume supports case aliases.
	f, _ := discoveryFixture(t, cliDiscoveryMain)
	workspaceCLIWrite(t, f.root, "content/page.nutria", "pkg content\nfun Helper() { }")
	lower, err := os.Stat(filepath.Join(f.root, "content/page.nutria"))
	if err != nil {
		t.Fatal(err)
	}
	upper, err := os.Stat(filepath.Join(f.root, "content/PAGE.nutria"))
	if err != nil || !os.SameFile(lower, upper) {
		t.Skip("case alias unavailable on this filesystem")
	}
	p := workspaceCLIInput{entry: "main.nutria", sources: []string{"main.nutria", "content/PAGE.nutria"}, discovery: []workspaceDiscoveryRule{{directory: "content", pattern: "*.nutria", read: true}}}
	if _, err := acquireWorkspace(context.Background(), f.root, p); err == nil || !strings.Contains(err.Error(), "aliases source") {
		t.Fatal("discovered alias not rejected", err)
	}
	p.discovery = nil
	p.inputs = []string{"content/page.nutria"}
	if _, err := acquireWorkspace(context.Background(), f.root, p); err == nil || !strings.Contains(err.Error(), "aliases source") {
		t.Fatal("exact read alias not rejected", err)
	}
}

func TestWorkspaceCLIDiscoveryCrossDirectoryLimits(t *testing.T) {
	f, _ := discoveryFixture(t, cliDiscoveryMain)
	for _, dir := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(f.root, dir), 0700); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < compiler.MaxWorkspaceListingEntries/2; i++ {
			if err := os.WriteFile(filepath.Join(f.root, dir, fmt.Sprintf("%04d.md", i)), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	p := workspaceCLIInput{entry: "main.nutria", sources: []string{"main.nutria"}, discovery: []workspaceDiscoveryRule{{directory: "a", pattern: "*.md"}, {directory: "b", pattern: "*.md"}}}
	if _, err := acquireWorkspace(context.Background(), f.root, p); err != nil {
		t.Fatal("exact aggregate name-only cap rejected", err)
	}
	for i := range p.discovery {
		p.discovery[i].read = true
	}
	if _, err := acquireWorkspace(context.Background(), f.root, p); err == nil || !strings.Contains(err.Error(), "input file limit") {
		t.Fatal("source excluded from file cap", err)
	}
	// Exactly 511 data files plus the source fit. An explicitly granted
	// matching file is deduplicated rather than consuming a second slot.
	if err := os.Remove(filepath.Join(f.root, "b", "0255.md")); err != nil {
		t.Fatal(err)
	}
	p.inputs = []string{"a/0000.md"}
	if _, err := acquireWorkspace(context.Background(), f.root, p); err != nil {
		t.Fatal("exact aggregate readable-file cap rejected", err)
	}
	p.inputs = append(p.inputs, "content/ignore.txt")
	if _, err := acquireWorkspace(context.Background(), f.root, p); err == nil || !strings.Contains(err.Error(), "input file limit") {
		t.Fatal("explicit read not counted alongside discovery", err)
	}
	p.inputs = nil
	for i := range p.discovery {
		p.discovery[i].read = false
	}
	workspaceCLIWrite(t, f.root, "b/extra1.md", "")
	workspaceCLIWrite(t, f.root, "b/extra2.md", "")
	if _, err := acquireWorkspace(context.Background(), f.root, p); err == nil || !strings.Contains(err.Error(), "result limit") {
		t.Fatal("aggregate listing cap bypassed", err)
	}
}

func TestWorkspaceCLIDiscoveryCrossDirectoryScanLimit(t *testing.T) {
	f, _ := discoveryFixture(t, cliDiscoveryMain)
	for _, dir := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(f.root, dir), 0700); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < maxWorkspaceDirectoryScan/2; i++ {
			if err := os.WriteFile(filepath.Join(f.root, dir, fmt.Sprintf("%04d.txt", i)), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	p := workspaceCLIInput{entry: "main.nutria", sources: []string{"main.nutria"}, discovery: []workspaceDiscoveryRule{{directory: "a", pattern: "*.md"}, {directory: "b", pattern: "*.md"}}}
	if _, err := acquireWorkspace(context.Background(), f.root, p); err != nil {
		t.Fatal("exact cross-directory scan cap rejected", err)
	}
	workspaceCLIWrite(t, f.root, "b/extra.txt", "")
	if _, err := acquireWorkspace(context.Background(), f.root, p); err == nil || !strings.Contains(err.Error(), "scan limit") {
		t.Fatal("aggregate nonmatch scan cap bypassed", err)
	}
}

func TestWorkspaceCLIDiscoveryCrossDirectoryAuthority(t *testing.T) {
	src := `pkg main
import (io/workspace, io/text)
fun Main(){
    for name := workspace.ListInputs("content") {Println(name)}
    for name := workspace.ListInputs("content/nested") {Println(text.Load(name))}
}`
	f, _ := discoveryFixture(t, src)
	workspaceCLIWrite(t, f.root, "content/nested/post.md", "nested body")
	writeDiscoveryManifest(t, f, `"discover":[{"directory":"content","pattern":"*.md"},{"directory":"content/nested","pattern":"*.md","read":true}]`)
	r, _ := workspaceCLIExecute(t, f.args(), "", 0)
	if r.Stdout != "content/a.md\ncontent/z.md\nnested body\n" {
		t.Fatal("listing escaped its immediate directory", r.Stdout)
	}
	// Read permission for the nested listing must not elevate a parent
	// names-only listing into readable input.
	workspaceCLIWrite(t, f.root, "main.nutria", strings.Replace(src, "Println(name)", "Println(text.Load(name))", 1))
	workspaceCLIExecute(t, f.args(), "", 1)
}
