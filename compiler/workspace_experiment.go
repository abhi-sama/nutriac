//go:build nutria_experimental_workspace

package compiler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

const workspaceVersion = 1
const workspaceInputBytes = 16 << 20
const workspaceSourceBytes = 8 << 20

// MaxWorkspaceInputFiles bounds the combined source and readable-data files.
const MaxWorkspaceInputFiles = 512

// WorkspaceSnapshotOptions are supplied by the trusted runner, never the guest.
// Data and source names are exact, slash-relative paths. ExpectedSHA256, if
// non-nil, must cover every source and data file (no extra or missing entries).
// InputListings independently grants sorted immediate file names (never file
// bytes); ExpectedListingSHA256 pins complete listing coverage, and is required
// when pinning files with listings. The caller may change maps and slices after
// sealing, but not concurrently with sealing.
type WorkspaceSnapshotOptions struct {
	Entry                        string
	Sources, Inputs              map[string]string
	ExpectedSHA256               map[string]string
	InputListings                map[string][]string
	ExpectedListingSHA256        map[string]string
	MaxInputBytes, MaxInputFiles int
}

type WorkspaceInputEntry struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type WorkspaceSnapshot struct {
	entry, digest, program string
	sources, inputs        map[string]string
	packages               map[string][]string
	listings               map[string]workspaceInputListing
	manifest               []WorkspaceInputEntry
}

func workspaceHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
func workspaceJSONHash(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func validWorkspaceInputName(name string) bool {
	return len(name) <= 1024 && utf8.ValidString(name) && validReadGrant(name) && strings.Count(name, "/") < 16
}

// SealWorkspace validates, detaches and hashes source and data bytes. It performs
// no host filesystem reads. A runner can acquire files from a trusted checkout,
// content-addressed store or expected digest manifest before calling it.
func SealWorkspace(options WorkspaceSnapshotOptions) (*WorkspaceSnapshot, error) {
	if !validWorkspaceInputName(options.Entry) || path.Dir(options.Entry) != "." || path.Ext(options.Entry) != ".nutria" {
		return nil, fmt.Errorf("workspace entry must name a root .nutria source")
	}
	if _, ok := options.Sources[options.Entry]; !ok {
		return nil, fmt.Errorf("workspace entry not supplied")
	}
	maxBytes, maxFiles := options.MaxInputBytes, options.MaxInputFiles
	if maxBytes == 0 {
		maxBytes = workspaceInputBytes
	}
	if maxFiles == 0 {
		maxFiles = MaxWorkspaceInputFiles
	}
	if maxBytes < 1 || maxBytes > workspaceInputBytes || maxFiles < 1 || maxFiles > MaxWorkspaceInputFiles {
		return nil, fmt.Errorf("invalid workspace snapshot ceilings")
	}
	if len(options.Sources) > maxFiles || len(options.Inputs) > maxFiles-len(options.Sources) {
		return nil, fmt.Errorf("workspace input file limit exceeded")
	}
	if options.ExpectedSHA256 != nil && len(options.ExpectedSHA256) != len(options.Sources)+len(options.Inputs) {
		return nil, fmt.Errorf("expected digests must cover all snapshot files")
	}
	s := &WorkspaceSnapshot{entry: strings.Clone(options.Entry), sources: map[string]string{}, inputs: map[string]string{}, packages: map[string][]string{}}
	total, sourceTotal := 0, 0
	var sourceManifest []WorkspaceInputEntry
	for _, group := range []struct {
		kind     string
		src, dst map[string]string
	}{{"source", options.Sources, s.sources}, {"input", options.Inputs, s.inputs}} {
		names := make([]string, 0, len(group.src))
		for name := range group.src {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			value := group.src[name]
			if !validWorkspaceInputName(name) || len(value) > sourceLimit || !utf8.ValidString(value) {
				return nil, fmt.Errorf("invalid or oversized snapshot file %q", name)
			}
			if len(value) > maxBytes-total {
				return nil, fmt.Errorf("workspace snapshot byte limit exceeded")
			}
			total += len(value)
			// All retained path headers must refer to a bounded owned string.
			name = strings.Clone(name)
			if group.kind == "source" {
				if path.Ext(name) != ".nutria" || len(value) > workspaceSourceBytes-sourceTotal {
					return nil, fmt.Errorf("invalid or oversized snapshot source %q", name)
				}
				sourceTotal += len(value)
				dir := path.Dir(name)
				if len(s.packages[dir]) >= 128 {
					return nil, fmt.Errorf("workspace package file limit exceeded")
				}
				s.packages[dir] = append(s.packages[dir], name)
				if len(s.packages) > 64 {
					return nil, fmt.Errorf("workspace package count exceeded")
				}
			} else if _, ok := s.sources[name]; ok {
				return nil, fmt.Errorf("source and data name conflict: %q", name)
			}
			hash := workspaceHash(value)
			if options.ExpectedSHA256 != nil && options.ExpectedSHA256[name] != hash {
				return nil, fmt.Errorf("snapshot digest mismatch for %q", name)
			}
			group.dst[name] = strings.Clone(value)
			e := WorkspaceInputEntry{name, group.kind, len(value), hash}
			s.manifest = append(s.manifest, e)
			if group.kind == "source" {
				sourceManifest = append(sourceManifest, e)
			}
		}
	}
	// No file may also be an ancestor directory, even across source/data namespaces.
	all := map[string]bool{}
	for _, e := range s.manifest {
		all[e.Path] = true
	}
	for _, e := range s.manifest {
		for parent := path.Dir(e.Path); parent != "."; parent = path.Dir(parent) {
			if all[parent] {
				return nil, fmt.Errorf("snapshot file is an ancestor: %q", parent)
			}
		}
	}
	if err := s.sealInputListings(options.InputListings, options.ExpectedListingSHA256, options.ExpectedSHA256 != nil, all); err != nil {
		return nil, err
	}
	sort.Slice(s.manifest, func(i, j int) bool { return s.manifest[i].Path < s.manifest[j].Path })
	s.digest = workspaceJSONHash(s.manifest)
	s.program = workspaceJSONHash(struct {
		Entry   string
		Sources []WorkspaceInputEntry
	}{s.entry, sourceManifest})
	return s, nil
}
func (s *WorkspaceSnapshot) Manifest() ([]WorkspaceInputEntry, string) {
	if s == nil {
		return nil, ""
	}
	return append([]WorkspaceInputEntry(nil), s.manifest...), s.digest
}

// sealedReadFS implements only exact file opens, with no OS fallback.
type sealedReadFS map[string]string

func (f sealedReadFS) Open(name string) (fs.File, error) {
	s, ok := f[name]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return &sealedReadFile{Reader: strings.NewReader(s), name: path.Base(name), size: int64(len(s))}, nil
}

type sealedReadFile struct {
	*strings.Reader
	name string
	size int64
}

func (f *sealedReadFile) Close() error               { return nil }
func (f *sealedReadFile) Stat() (fs.FileInfo, error) { return f, nil }
func (f *sealedReadFile) Name() string               { return f.name }
func (f *sealedReadFile) Size() int64                { return f.size }
func (f *sealedReadFile) Mode() fs.FileMode          { return 0400 }
func (f *sealedReadFile) ModTime() time.Time         { return time.Time{} }
func (f *sealedReadFile) IsDir() bool                { return false }
func (f *sealedReadFile) Sys() any                   { return nil }

type workspaceExperimentState struct{ virtual *workspaceRun }

func (m *machine) workspaceRequireInput(at token.Pos, name string) {
	if m.virtual == nil {
		return
	}
	if !validWorkspaceInputName(name) {
		m.fail(at, "invalid sealed input path")
	}
	value, ok := m.virtual.snapshot.inputs[name]
	if !ok {
		failEmbedded(at, token.EmbeddedDenied, "workspace input was not sealed: "+name)
	}
	// Reserve the known full file charge before opening or allocating read buffers.
	// This also bounds repeated line-stream opens, even on early exit.
	m.charge(at, workspaceUnits(len(value)))
}

func (m *machine) workspaceImport(name string, at token.Pos) (*module, bool) {
	if m.virtual == nil {
		return nil, false
	}
	if name == "io/workspace" {
		return workspaceModule(), true
	}
	if !validWorkspaceInputName(name) {
		m.fail(at, "invalid sealed package import %q", name)
	}
	return m.loadSealedPackage(name, at), true
}

func (m *machine) loadSealedPackage(dir string, at token.Pos) *module {
	if m.loading[dir] {
		m.fail(at, "sealed package import cycle involving %s", dir)
	}
	if p := m.loaded[dir]; p != nil {
		return p
	}
	names := m.virtual.snapshot.packages[dir]
	if len(names) == 0 {
		panic(&token.Diagnostic{At: at, Code: token.UnresolvedImport, Message: fmt.Sprintf("sealed package not supplied: %q", dir)})
	}
	m.loading[dir] = true
	defer delete(m.loading, dir)
	pkg := &module{funcs: map[string]*function{}}
	files := make([]*ast.Program, 0, len(names))
	for _, name := range names {
		if err := m.embedded.ctx.Err(); err != nil {
			panic(embeddedCancellation{err})
		}
		code := m.virtual.snapshot.sources[name]
		p, err := Parse(name, code)
		if err != nil {
			panic(err)
		}
		if !packageName(p.Package.Text) {
			m.fail(p.Package.At, "invalid package name")
		}
		if pkg.name == "" {
			pkg.name = p.Package.Text
		}
		if pkg.name != p.Package.Text {
			m.fail(p.Package.At, "inconsistent sealed package names")
		}
		files = append(files, p)
	}
	m.linkPackage(pkg, files, dir)
	m.loaded[dir] = pkg
	return pkg
}

// WorkspaceRunOptions cannot grant ambient live capabilities. Zero limits use
// the hard prototype ceiling; a positive override can only lower the ceiling.
type WorkspaceRunOptions struct {
	Args     []string
	MaxSteps int
	Limits   WorkspaceLimits
}

type WorkspaceOutputEntry struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256,omitempty"`
}
type WorkspaceManifest struct {
	Version              int                    `json:"version"`
	Program              string                 `json:"program"`
	InputSnapshot        string                 `json:"input_snapshot"`
	Runtime              string                 `json:"runtime"`
	RunOptions           string                 `json:"run_options"`
	Files                []WorkspaceOutputEntry `json:"files"`
	TotalFiles           int                    `json:"total_files"`
	TotalDirectories     int                    `json:"total_directories"`
	TotalBytes           int                    `json:"total_bytes"`
	Steps                int                    `json:"steps"`
	MaxSteps             int                    `json:"max_steps"`
	Limits               WorkspaceLimits        `json:"limits"`
	Operations           int                    `json:"operations"`
	CumulativeWriteBytes int                    `json:"cumulative_write_bytes"`
}

type WorkspaceResult struct {
	sealed   bool
	manifest WorkspaceManifest
	digest   string
	nodes    map[string]workspaceNode
	stdout   string
}

func (r *WorkspaceResult) Manifest() (WorkspaceManifest, string) {
	if r == nil || !r.sealed {
		return WorkspaceManifest{}, ""
	}
	m := r.manifest
	m.Files = append([]WorkspaceOutputEntry{}, m.Files...)
	return m, r.digest
}
func (r *WorkspaceResult) Stdout() string {
	if r == nil || !r.sealed {
		return ""
	}
	return r.stdout
}

// File returns an immutable string; the underlying output tree is never exposed.
func (r *WorkspaceResult) File(name string) (string, bool) {
	if r == nil || !r.sealed {
		return "", false
	}
	v, ok := r.nodes[name]
	return v.text, ok && !v.dir
}

func workspaceRuntimeIdentity() string {
	// In-process approval only, not a cross-process attestation. Include VCS
	// build settings when present; no filesystem probing at runtime.
	identity := "nutria-workspace-v1/" + runtime.Version()
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" || s.Key == "vcs.modified" || s.Key == "-tags" {
				identity += "/" + s.Key + "=" + s.Value
			}
		}
	}
	return identity
}

// RunWorkspace executes a multi-source sealed snapshot completely in memory.
// On failure or cancellation it returns no publishable result.
func RunWorkspace(ctx context.Context, snapshot *WorkspaceSnapshot, options WorkspaceRunOptions) (_ *WorkspaceResult, err error) {
	if ctx == nil || snapshot == nil || snapshot.digest == "" {
		return nil, fmt.Errorf("sealed snapshot and context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limits, err := workspaceLimits(options.Limits)
	if err != nil {
		return nil, err
	}
	maxSteps := options.MaxSteps
	if maxSteps == 0 {
		maxSteps = DefaultRunSteps
	}
	if maxSteps < 1 || maxSteps > MaxRunSteps {
		return nil, fmt.Errorf("invalid workspace step limit")
	}
	if err := checkScriptArgs(options.Args); err != nil {
		return nil, err
	}
	args := make([]string, len(options.Args))
	for i, a := range options.Args {
		args[i] = strings.Clone(a)
	}
	var stdout bytes.Buffer
	w := &workspaceRun{snapshot: snapshot, limits: limits, nodes: map[string]workspaceNode{}, aliases: map[string]string{}}
	m := machine{out: &stdout, root: ".", extension: ".nutria", scriptArgs: args, embedded: &embeddedRun{ctx: ctx, done: ctx.Done(), read: sealedReadFS(snapshot.inputs)}, loaded: map[string]*module{}, loading: map[string]bool{}, stepBudgetDelta: maxSteps - DefaultRunSteps}
	m.virtual = w
	defer func() {
		if v := recover(); v != nil {
			if c, ok := v.(embeddedCancellation); ok {
				err = c.err
				return
			}
			panic(v)
		}
	}()
	defer m.captureDiagnostic(&err)
	pkg := m.loadSealedPackage(".", token.Pos{File: snapshot.entry, Line: 1, Column: 1})
	entry := m.mainEntry(pkg, token.Pos{File: snapshot.entry, Line: 1, Column: 1})
	m.call(entry, entry.decl.Name.At, nil)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	manifest := WorkspaceManifest{Version: workspaceVersion, Program: snapshot.program, InputSnapshot: snapshot.digest, Runtime: workspaceRuntimeIdentity(), RunOptions: workspaceJSONHash(struct {
		Args     []string
		MaxSteps int
		Limits   WorkspaceLimits
	}{args, maxSteps, limits}), Files: make([]WorkspaceOutputEntry, 0, len(w.nodes)), TotalFiles: w.files, TotalDirectories: w.dirs, TotalBytes: w.retained, Steps: m.steps, MaxSteps: maxSteps, Limits: limits, Operations: w.operations, CumulativeWriteBytes: w.written}
	names := make([]string, 0, len(w.nodes))
	for name := range w.nodes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n := w.nodes[name]
		e := WorkspaceOutputEntry{Path: name, Kind: "directory"}
		if !n.dir {
			e.Kind = "file"
			e.Bytes = len(n.text)
			e.SHA256 = workspaceHash(n.text)
		}
		manifest.Files = append(manifest.Files, e)
	}
	digest := workspaceJSONHash(manifest)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &WorkspaceResult{sealed: true, manifest: manifest, digest: digest, nodes: w.nodes, stdout: stdout.String()}, nil
}
