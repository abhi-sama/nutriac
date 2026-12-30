//go:build nutria_experimental_workspace

package compiler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

const discoverySource = `pkg main
import (io/workspace, collections/list, io/text)
fun Main() {
    let names = workspace.ListInputs("content")
    for name := names { Println(name) }
    list.Append(names, "untrusted")
    Println(Len(workspace.ListInputs("content")))
    Println(Len(workspace.ListInputs("empty")))
}`

func TestWorkspaceDiscoveryDetachedSortedAndBoundIdentity(t *testing.T) {
	ctx := context.Background()
	names := []string{"content/z.md", "content/a.md"}
	listings := map[string][]string{"content": names, "empty": {}}
	opts := WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": discoverySource}, InputListings: listings}
	s, err := SealWorkspace(opts)
	if err != nil {
		t.Fatal(err)
	}
	_, digest := s.Manifest()
	opts.InputListings = map[string][]string{"empty": nil, "content": {"content/a.md", "content/z.md"}}
	s2, err := SealWorkspace(opts)
	if err != nil {
		t.Fatal(err)
	}
	_, digest2 := s2.Manifest()
	if digest != digest2 {
		t.Fatal("listing order affected identity")
	}
	// A listing-only filename or authorized empty directory changes identity.
	opts.InputListings = map[string][]string{"content": {"content/a.md", "content/z.md"}}
	s3, err := SealWorkspace(opts)
	if err != nil {
		t.Fatal(err)
	}
	_, digest3 := s3.Manifest()
	if digest == digest3 {
		t.Fatal("empty listing not bound")
	}
	names[0] = "content/replaced.md"
	delete(listings, "empty")
	r, err := RunWorkspace(ctx, s, WorkspaceRunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Stdout() != "content/a.md\ncontent/z.md\n2\n0\n" {
		t.Fatal(r.Stdout())
	}
	m, _ := r.Manifest()
	if m.InputSnapshot != digest {
		t.Fatal("output manifest not bound to listing identity")
	}
	exact, err := RunWorkspace(ctx, s, WorkspaceRunOptions{MaxSteps: m.Steps})
	if err != nil || exact.Stdout() != r.Stdout() {
		t.Fatal("exact budget", err)
	}
	if short, err := RunWorkspace(ctx, s, WorkspaceRunOptions{MaxSteps: m.Steps - 1}); short != nil || err == nil {
		t.Fatal("one-less budget accepted")
	}
}

func TestWorkspaceDiscoveryReadAndListingAreIndependent(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		inputs    map[string]string
		listings  map[string][]string
		expected  string
		denied    bool
	}{
		{"listing only", `import (io/workspace,io/text)
fun Main(){Println(workspace.ListInputs("content")); Println(text.Load("content/a.md"))}`, nil, map[string][]string{"content": {"content/a.md"}}, "", true},
		{"read only", `import (io/workspace,io/text)
fun Main(){Println(text.Load("content/a.md")); Println(workspace.ListInputs("content"))}`, map[string]string{"content/a.md": "body"}, nil, "", true},
		{"both", `import (io/workspace,io/text)
fun Main(){for name := workspace.ListInputs("content"){Println(text.Load(name))}}`, map[string]string{"content/a.md": "body"}, map[string][]string{"content": {"content/a.md"}}, "body\n", false},
		{"not listed", `import io/workspace
fun Main(){Println(workspace.ListInputs("secret"))}`, nil, map[string][]string{"content": {}}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := SealWorkspace(WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": "pkg main\n" + tc.src}, Inputs: tc.inputs, InputListings: tc.listings})
			if err != nil {
				t.Fatal(err)
			}
			r, err := RunWorkspace(context.Background(), s, WorkspaceRunOptions{})
			if tc.denied {
				var d *token.Diagnostic
				if r != nil || !errors.As(err, &d) || d.Code != token.EmbeddedDenied {
					t.Fatalf("authority not denied: %v %v", r, err)
				}
			} else if err != nil || r.Stdout() != tc.expected {
				t.Fatal(r, err)
			}
		})
	}
}

func TestWorkspaceDiscoveryValidationAndPins(t *testing.T) {
	opts := WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": discoverySource}, Inputs: map[string]string{"file": "x"}}
	many := make([]string, MaxWorkspaceListingEntries+1)
	for i := range many {
		many[i] = fmt.Sprintf("content/%d.md", i)
	}
	for _, bad := range []map[string][]string{
		{"": {}}, {"../outside": {}}, {"file": {}}, {"file/sub": {}}, {"content": {"other/a.md"}},
		{"content": {"content/a/child.md"}}, {"content": {"content/a.md", "content/a.md"}},
		{"content": {"content/a.md"}, "content/a.md": {}}, {"content": many},
	} {
		opts.InputListings = bad
		if _, err := SealWorkspace(opts); err == nil {
			t.Fatalf("invalid listing accepted: %.200v", bad)
		}
	}
	opts.InputListings = map[string][]string{"content": {"content/a.md"}}
	opts.ExpectedSHA256 = map[string]string{"main.nutria": workspaceHash(discoverySource), "file": workspaceHash("x")}
	if _, err := SealWorkspace(opts); err == nil {
		t.Fatal("unpinned listing accepted with pinned files")
	}
	raw, _ := json.Marshal([]string{"content/a.md"})
	opts.ExpectedListingSHA256 = map[string]string{"content": workspaceHash(string(raw))}
	if _, err := SealWorkspace(opts); err != nil {
		t.Fatal(err)
	}
	opts.InputListings["content"] = []string{"content/b.md"}
	if _, err := SealWorkspace(opts); err == nil || !strings.Contains(err.Error(), "listing digest mismatch") {
		t.Fatal(err)
	}
}

func TestWorkspaceDiscoveryMetersReturnedNames(t *testing.T) {
	src := `pkg main
import io/workspace
fun Main(){let _ = workspace.ListInputs("content")}`
	run := func(name string) int {
		s, err := SealWorkspace(WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": src}, InputListings: map[string][]string{"content": {name}}})
		if err != nil {
			t.Fatal(err)
		}
		r, err := RunWorkspace(context.Background(), s, WorkspaceRunOptions{})
		if err != nil {
			t.Fatal(err)
		}
		m, _ := r.Manifest()
		return m.Steps
	}
	a, b := "content/x", "content/"+strings.Repeat("x", 240)
	if got, want := run(b)-run(a), workspaceUnits(len(b))-workspaceUnits(len(a)); got != want {
		t.Fatalf("name metering got %d want %d", got, want)
	}
}

func TestWorkspaceDiscoveryCanonicalDigestAndCrossDirectoryLimits(t *testing.T) {
	names := []string{"content/z.md", "content/a.md"}
	digest, size := WorkspaceListingDigest(names)
	raw, _ := json.Marshal([]string{"content/a.md", "content/z.md"})
	if digest != workspaceHash(string(raw)) || size != len(raw) || names[0] != "content/z.md" {
		t.Fatal("canonical digest changed input or encoding")
	}
	emptyA, sizeA := WorkspaceListingDigest(nil)
	emptyB, sizeB := WorkspaceListingDigest([]string{})
	if emptyA != emptyB || emptyA != workspaceHash("[]") || sizeA != 2 || sizeB != 2 {
		t.Fatal("empty listing encoding diverged")
	}
	opts := WorkspaceSnapshotOptions{Entry: "main.nutria", Sources: map[string]string{"main.nutria": "pkg main\nfun Main() {}"}, InputListings: map[string][]string{}}
	for _, dir := range []string{"a", "b"} {
		for i := 0; i < MaxWorkspaceListingEntries/2; i++ {
			opts.InputListings[dir] = append(opts.InputListings[dir], fmt.Sprintf("%s/%04d.md", dir, i))
		}
	}
	if _, err := SealWorkspace(opts); err != nil {
		t.Fatal("exact aggregate listing cap rejected", err)
	}
	opts.InputListings["b"] = append(opts.InputListings["b"], "b/extra.md")
	if _, err := SealWorkspace(opts); err == nil {
		t.Fatal("cross-directory entry cap bypassed")
	}
	opts.InputListings = map[string][]string{}
	for i := 0; i < MaxWorkspaceListingDirectories; i++ {
		opts.InputListings[fmt.Sprintf("dir%02d", i)] = nil
	}
	if _, err := SealWorkspace(opts); err != nil {
		t.Fatal("exact directory cap rejected", err)
	}
	opts.InputListings["extra"] = nil
	if _, err := SealWorkspace(opts); err == nil {
		t.Fatal("directory cap bypassed")
	}
}
