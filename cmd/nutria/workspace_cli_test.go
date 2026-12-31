//go:build nutria_experimental_workspace && (darwin || linux)

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	return append([]string{"workspace", "--root", f.root, "--manifest", f.manifest, "--trust-acquisition"}, extra...)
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
	// Neither a preview digest nor an old, declined request can authorize a fresh request.
	args := f.args("--destination", f.destination, "--approve")
	workspaceCLIExecute(t, args, preview.Digest+"\n", 1)
	oldLine, _, _ := strings.Cut(prompt, "\n")
	workspaceCLIExecute(t, args, fmt.Sprintf("%x\n", sha256.Sum256([]byte(oldLine))), 1)
	noWorkspaceCLIDestination(t, f)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	var stdout bytes.Buffer
	stderr := &workspaceApprovalReply{pipe: w}
	if code := runCLIWithInput(args, r, &stdout, stderr); code != 0 {
		t.Fatalf("fresh confirmation exit %d: %s", code, stderr.buf.String())
	}
	var published workspaceCLIResult
	if err := json.Unmarshal(stdout.Bytes(), &published); err != nil {
		t.Fatal(err)
	}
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
func TestWorkspaceCLIJSONUnicodeScalars(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		want      bool
	}{
		{"low surrogate key", `{"\udfff":1}`, false},
		{"high surrogate value", `{"x":"\ud800"}`, false},
		{"high and non-surrogate", `{"x":"\ud83e\u0041"}`, false},
		{"valid pair", `{"x":"\ud83e\udda6"}`, true},
		{"literal replacement", `{"x":"�"}`, true},
		{"escaped replacement", `{"x":"\ufffd"}`, true},
		{"escaped backslash", `{"x":"\\ud800"}`, true},
		{"invalid UTF-8", "{\"x\":\"\xff\"}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := workspaceJSON([]byte(tc.raw)); got != tc.want {
				t.Fatalf("workspaceJSON(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
	// Both workspace control documents must reject invalid scalars before
	// they are decoded into a path or policy argument.
	for _, escape := range []string{`\ud800`, `\udfff`, `\ud83e\u0041`} {
		manifest := fmt.Sprintf(`{"version":1,"entry":"main.nutria","sources":["main.nutria"],"inputs":["data/%s.txt"]}`, escape)
		if _, err := parseWorkspaceInput([]byte(manifest)); err == nil || !strings.Contains(err.Error(), "invalid workspace manifest JSON") {
			t.Fatalf("manifest accepted invalid scalar %q or reported wrong error: %v", escape, err)
		}
		policy := fmt.Sprintf(`{"version":1,"destination":"/dist/%s","max_files":1,"max_bytes":100,"max_directories":1,"extensions":[".html"]}`, escape)
		if _, err := parseWorkspacePolicy([]byte(policy)); err == nil || !strings.Contains(err.Error(), "invalid workspace policy JSON") {
			t.Fatalf("policy accepted invalid scalar %q or reported wrong error: %v", escape, err)
		}
	}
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

func TestWorkspaceCLIRejectsNoncanonicalControlPaths(t *testing.T) {
	f := makeWorkspaceCLIFixture(t)
	// Keep traversal literal: filepath.Join would erase the attack itself.
	if err := os.Symlink(f.root, filepath.Join(f.control, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		f.control + "/alias/../manifest.json",
		f.control + "/./manifest.json",
		f.control + "//manifest.json",
		"manifest.json",
		"../manifest.json",
	} {
		if _, err := loadWorkspaceControl(context.Background(), name); err == nil {
			t.Fatal("accepted noncanonical control path", name)
		}
	}
	// A syntactically canonical symlink path must still be rejected by openat.
	if err := os.Symlink(f.manifest, filepath.Join(f.control, "linked.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := loadWorkspaceControl(context.Background(), filepath.Join(f.control, "linked.json")); err == nil {
		t.Fatal("followed control-file symlink")
	}
	workspaceCLIExecute(t, f.args(), "", 0)
	noWorkspaceCLIDestination(t, f)
}

func TestWorkspaceCLITrustAndDirectoryModes(t *testing.T) {
	f := makeWorkspaceCLIFixture(t)
	withoutFlag := f.args()[:len(f.args())-1]
	if !workspaceRequiresTrustedAcquisition {
		workspaceCLIExecute(t, withoutFlag, "", 0)
		return
	}
	_, errout := workspaceCLIExecute(t, withoutFlag, "", 2)
	if !strings.Contains(errout, "--trust-acquisition") {
		t.Fatal(errout)
	}
	for _, dir := range []string{f.root, filepath.Join(f.root, "data"), f.control} {
		if err := os.Chmod(dir, 0777); err != nil {
			t.Fatal(err)
		}
		_, errout = workspaceCLIExecute(t, f.args(), "", 2)
		if !strings.Contains(errout, "not group/world writable") {
			t.Fatal(errout)
		}
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	workspaceCLIExecute(t, f.args(), "", 0)
}

func TestWorkspaceCLIApprovalCancellationDoesNotConsumeLaterInput(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- readWorkspaceApproval(ctx, r, "expected\n") }()
	// An open pipe with no bytes must wake on cancellation, without closing
	// the caller's descriptor or starting a second, abandoned reader.
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("want cancellation, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("approval did not cancel")
	}
	if _, err := w.WriteString("next\nfollowing\n"); err != nil {
		t.Fatal(err)
	}
	later, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := readWorkspaceApproval(later, r, "next\n"); err != nil {
		t.Fatalf("next input lost: %v", err)
	}
	if err := readWorkspaceApproval(later, r, "following\n"); err != nil {
		t.Fatalf("following input consumed by read-ahead: %v", err)
	}
}

// Respond to the actual displayed request through an OS pipe, exercising the
// same bounded polling reader used by a native CLI caller.
type workspaceApprovalReply struct {
	buf  bytes.Buffer
	pipe *os.File
	sent bool
}

func (w *workspaceApprovalReply) Write(p []byte) (int, error) {
	n, err := w.buf.Write(p)
	if err != nil {
		return n, err
	}
	if !w.sent && strings.Contains(w.buf.String(), "Type request SHA-256 ") {
		line, _, ok := strings.Cut(w.buf.String(), "\n")
		if !ok {
			return n, fmt.Errorf("missing request")
		}
		w.sent = true
		_, err = w.pipe.WriteString(fmt.Sprintf("%x\n", sha256.Sum256([]byte(line))))
	}
	return n, err
}

func TestWorkspaceCLIMalformedPolicyRejectedBeforeGuest(t *testing.T) {
	f := makeWorkspaceCLIFixture(t)
	policy := filepath.Join(f.control, "policy.json")
	workspaceCLIWrite(t, f.root, "main.nutria", "pkg main\nimport os/cli\nfun Main(){ cli.Fail(\"guest ran\") }")
	for _, ext := range []string{"html", ".HTML", ".", ".bad/path", "." + strings.Repeat("x", 32)} {
		body := fmt.Sprintf(`{"version":1,"destination":%q,"max_files":1,"max_bytes":100,"max_directories":1,"extensions":[%q]}`, f.destination, ext)
		workspaceCLIWrite(t, f.control, "policy.json", body)
		_, errout := workspaceCLIExecute(t, f.args("--destination", f.destination, "--policy", policy), "", 2)
		if !strings.Contains(errout, "invalid publication extension") || strings.Contains(errout, "guest ran") {
			t.Fatal(errout)
		}
	}
	workspaceCLIExecute(t, f.args("--destination", f.control+"/bad name", "--approve"), "", 2)
	noWorkspaceCLIDestination(t, f)
}

func TestWorkspaceCLIBoundedAcquisition(t *testing.T) {
	root := workspaceCLITestDir(t)
	fd, err := openWorkspaceRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	for _, size := range []int{0, 1, 4096, 1 << 20} {
		body := strings.Repeat("x", size)
		workspaceCLIWrite(t, root, "data", body)
		got, err := readWorkspaceFile(context.Background(), fd, "data", size)
		if err != nil || string(got) != body {
			t.Fatalf("size %d: %v", size, err)
		}
		if size > 0 {
			if _, err := readWorkspaceFile(context.Background(), fd, "data", size-1); err == nil {
				t.Fatal("exceeded budget")
			}
		}
	}
}

func TestWorkspaceCLISizedReadRejectsGrowthAndShrink(t *testing.T) {
	for _, tc := range []struct {
		data  string
		size  int64
		limit int
	}{
		{"abc", 2, 10}, {"a", 2, 10}, {"x", 0, 0}, {"a", 1, 0}, {"", -1, 0},
	} {
		if _, err := readWorkspaceSized(strings.NewReader(tc.data), tc.size, tc.limit); err == nil {
			t.Fatalf("accepted inconsistent size: %+v", tc)
		}
	}
}

func TestWorkspaceCLIClosedApprovalInput(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := readWorkspaceApproval(ctx, r, "expected\n"); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("closed input must fail promptly, got %v", err)
	}
}

func TestWorkspaceCLIApprovalDisplaySafeExactJSON(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	dest := "/trusted/abc\u202efed\u2069\u007f\u0085\U0001f600/dist"
	req := compiler.WorkspacePublicationRequest{Destination: dest, ParentIdentity: "parent", ManifestSHA256: strings.Repeat("a", 64)}
	out := &workspaceApprovalReply{pipe: w}
	if err := confirmWorkspaceRequest(context.Background(), r, out, req); err != nil {
		t.Fatal(err)
	}
	line, prompt, ok := strings.Cut(out.buf.String(), "\n")
	if !ok {
		t.Fatal("missing request line")
	}
	for _, c := range []byte(line) {
		if c < 32 || c >= 127 {
			t.Fatal("non-ASCII terminal character in request display")
		}
	}
	var decoded struct {
		compiler.WorkspacePublicationRequest
		Nonce string
	}
	if err := json.Unmarshal([]byte(line), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Destination != dest || decoded.ParentIdentity != req.ParentIdentity || decoded.ManifestSHA256 != req.ManifestSHA256 || len(decoded.Nonce) != 32 {
		t.Fatal("escaped request did not round-trip")
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(line)))
	if !strings.Contains(prompt, digest) {
		t.Fatal("displayed digest does not match exact escaped request")
	}
}

func TestWorkspaceCLIDarwinAncestorModes(t *testing.T) {
	if !workspaceRequiresTrustedAcquisition {
		t.Skip("Darwin trust checks only")
	}
	base := workspaceCLITestDir(t)
	ancestor := filepath.Join(base, "ancestor")
	root := filepath.Join(ancestor, "root")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ancestor, 0777); err != nil {
		t.Fatal(err)
	}
	if fd, err := openWorkspaceRoot(root); err == nil {
		unix.Close(fd)
		t.Fatal("accepted writable non-sticky ancestor")
	}
	if err := os.Chmod(ancestor, os.ModeSticky|0777); err != nil {
		t.Fatal(err)
	}
	fd, err := openWorkspaceRoot(root)
	if err != nil {
		t.Fatal("trusted sticky ancestor rejected", err)
	}
	unix.Close(fd)
	// An ancestor exception cannot make a selected acquisition root writable.
	if fd, err := openWorkspaceRoot(ancestor); err == nil {
		unix.Close(fd)
		t.Fatal("accepted writable selected root")
	}
	if err := os.Chmod(ancestor, 0700); err != nil {
		t.Fatal(err)
	}
}

type workspaceFailReportWriter struct{}

func (workspaceFailReportWriter) Write([]byte) (int, error) {
	return 0, fmt.Errorf("injected reporting error")
}
func TestWorkspaceCLIReportFailurePreservesCommit(t *testing.T) {
	f := makeWorkspaceCLIFixture(t)
	var errout bytes.Buffer
	if code := runCLIWithInput(f.args(), strings.NewReader(""), workspaceFailReportWriter{}, &errout); code == 0 {
		t.Fatal("preview should report writer error")
	}
	noWorkspaceCLIDestination(t, f)
	policy := fmt.Sprintf(`{"version":1,"destination":%q,"max_files":1,"max_bytes":100,"max_directories":1,"extensions":[".html"]}`, f.destination)
	workspaceCLIWrite(t, f.control, "policy.json", policy)
	errout.Reset()
	if code := runCLIWithInput(f.args("--destination", f.destination, "--policy", filepath.Join(f.control, "policy.json")), strings.NewReader(""), workspaceFailReportWriter{}, &errout); code == 0 || !strings.Contains(errout.String(), "publication succeeded but reporting failed") {
		t.Fatal("committed result must distinguish reporting failure", code, errout.String())
	}
	data, err := os.ReadFile(filepath.Join(f.destination, "site/index.html"))
	if err != nil || string(data) != "hello Nutria" {
		t.Fatalf("committed output missing: %q %v", data, err)
	}
}
