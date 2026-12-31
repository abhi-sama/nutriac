//go:build nutria_experimental_workspace && (darwin || linux)

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/compiler"
	"golang.org/x/sys/unix"
)

const workspaceCLIAvailable = true
const workspaceHelpLine = "  workspace                Run an experimental sealed workspace\n"

const workspaceCLIHelp = `Experimental sealed workspace (Linux/macOS only)

Usage:
  nutria workspace --root DIR --manifest FILE [--trust-acquisition] [--max-steps N] [-- ARGS...]
  nutria workspace --root DIR --manifest FILE --destination DIR --approve [--trust-acquisition] [-- ARGS...]
  nutria workspace --root DIR --manifest FILE --destination DIR --policy FILE [--trust-acquisition] [-- ARGS...]

Preview is the default: no host outputs are created. The runner selects exact
source and data paths in a version-1 manifest. Optional discover rules enumerate
bounded immediate files before sealing, with separate explicit read permission.
All input bytes are sealed before
execution. --approve requires typing the fresh request digest after reviewing the
exact publication request; --policy validates a trusted version-1 output policy.
Root, manifest, policy and destination paths must be canonical and absolute.
macOS requires --trust-acquisition: the runner controls acquisition directories
and prevents untrusted entry replacement (including through ACLs). Linux pins
regular files via kernel procfs. The destination must have a trusted parent.
JSON output contains the frozen manifest, digest and captured guest stdout.
`

type workspaceCLIInput struct {
	entry            string
	sources, inputs  []string
	expected         map[string]string
	discovery        []workspaceDiscoveryRule
	expectedListings map[string]string
}

func workspaceJSON(data []byte) bool {
	return utf8.Valid(data) && json.Valid(data) && compiler.ValidJSONSurrogates(data)
}

func workspaceString(value []byte, field string) (string, error) {
	var s string
	if len(value) == 0 || value[0] != '"' || json.Unmarshal(value, &s) != nil || s == "" {
		return "", fmt.Errorf("%s must be a nonempty string", field)
	}
	return s, nil
}
func workspaceDigest(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && s == strings.ToLower(s)
}

func parseWorkspaceInput(data []byte) (workspaceCLIInput, error) {
	var p workspaceCLIInput
	if !workspaceJSON(data) {
		return p, fmt.Errorf("invalid workspace manifest JSON")
	}
	var version bool
	err := policyObject(data, "manifest", func(key string, value json.RawMessage) error {
		var err error
		switch key {
		case "version":
			if string(value) != "1" {
				return fmt.Errorf("manifest version must be 1")
			}
			version = true
		case "entry":
			p.entry, err = workspaceString(value, key)
		case "sources":
			p.sources, err = policyStrings(value, key)
		case "inputs":
			p.inputs, err = policyStrings(value, key)
		case "discover":
			p.discovery, err = parseWorkspaceDiscovery(value)
		case "expected_listing_sha256":
			p.expectedListings = map[string]string{}
			err = policyObject(value, key, func(dir string, raw json.RawMessage) error {
				hash, e := workspaceString(raw, "expected listing digest")
				if e != nil || !workspaceDigest(hash) {
					return fmt.Errorf("invalid expected listing SHA-256 for %q", dir)
				}
				p.expectedListings[dir] = hash
				return nil
			})
		case "expected_sha256":
			p.expected = map[string]string{}
			err = policyObject(value, key, func(name string, raw json.RawMessage) error {
				hash, err := workspaceString(raw, "expected digest")
				if err != nil || !workspaceDigest(hash) {
					return fmt.Errorf("invalid expected SHA-256 for %q", name)
				}
				p.expected[name] = hash
				return nil
			})
		default:
			return unknownPolicyField("manifest", key)
		}
		return err
	})
	if err != nil {
		return p, err
	}
	if !version || len(p.sources) == 0 || len(p.sources)+len(p.inputs) > compiler.MaxWorkspaceInputFiles || path.Dir(p.entry) != "." || path.Ext(p.entry) != ".nutria" {
		return p, fmt.Errorf("manifest requires version 1, a root .nutria entry and 1–%d exact files", compiler.MaxWorkspaceInputFiles)
	}
	seen := map[string]bool{}
	foundEntry := false
	packages := map[string]int{}
	for i, group := range [][]string{p.sources, p.inputs} {
		for _, name := range group {
			if len(name) > 1024 || strings.Count(name, "/") >= 16 || compiler.ValidateReadGrants([]string{name}) != nil || seen[name] {
				return p, fmt.Errorf("invalid or duplicate manifest path %q", name)
			}
			if i == 0 {
				if path.Ext(name) != ".nutria" {
					return p, fmt.Errorf("source must end in .nutria: %q", name)
				}
				foundEntry = foundEntry || name == p.entry
				packages[path.Dir(name)]++
				if packages[path.Dir(name)] > 128 || len(packages) > 64 {
					return p, fmt.Errorf("manifest exceeds source package limits")
				}
			}
			seen[name] = true
			if p.expected != nil && !workspaceDigest(p.expected[name]) {
				return p, fmt.Errorf("missing expected digest for %q", name)
			}
		}
	}
	if !foundEntry || (p.expected != nil && (len(p.expected) > compiler.MaxWorkspaceInputFiles || (len(p.discovery) == 0 && len(p.expected) != len(seen)))) {
		return p, fmt.Errorf("entry or complete expected digest coverage missing")
	}
	for name := range seen {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if seen[parent] {
				return p, fmt.Errorf("manifest file is also a directory: %q", parent)
			}
		}
	}
	if err := validateWorkspaceDiscoveryPins(p); err != nil {
		return p, err
	}
	sort.Strings(p.sources)
	sort.Strings(p.inputs)
	return p, nil
}

func parseWorkspacePolicy(data []byte) (compiler.WorkspacePublicationPolicy, error) {
	var p compiler.WorkspacePublicationPolicy
	if !workspaceJSON(data) {
		return p, fmt.Errorf("invalid workspace policy JSON")
	}
	var version, directories bool
	err := policyObject(data, "publication policy", func(key string, value json.RawMessage) error {
		var err error
		switch key {
		case "version":
			if string(value) != "1" {
				return fmt.Errorf("policy version must be 1")
			}
			version = true
		case "destination":
			p.Destination, err = workspaceString(value, key)
		case "expected_program", "expected_input_snapshot":
			s, e := workspaceString(value, key)
			if e != nil || !workspaceDigest(s) {
				return fmt.Errorf("%s must be a lowercase SHA-256", key)
			}
			if key == "expected_program" {
				p.ExpectedProgram = s
			} else {
				p.ExpectedInputSnapshot = s
			}
		case "max_files", "max_bytes", "max_directories":
			var n int
			if len(value) == 0 || value[0] < '0' || value[0] > '9' || json.Unmarshal(value, &n) != nil || n < 0 {
				return fmt.Errorf("%s must be a nonnegative integer", key)
			}
			switch key {
			case "max_files":
				p.MaxFiles = n
			case "max_bytes":
				p.MaxBytes = n
			case "max_directories":
				p.MaxDirectories = n
				directories = true
			}
		case "extensions":
			p.Extensions, err = policyStrings(value, key)
		default:
			return unknownPolicyField("publication policy", key)
		}
		return err
	})
	if err != nil {
		return p, err
	}
	if !version || !directories || p.Destination == "" || p.MaxFiles < 1 || p.MaxBytes < 1 || len(p.Extensions) == 0 {
		return p, fmt.Errorf("policy requires version 1, destination, positive file/byte limits, explicit directory limit and extensions")
	}
	if err := compiler.ValidateWorkspaceDestination(p.Destination); err != nil {
		return p, err
	}
	return p, compiler.ValidateWorkspaceExtensions(p.Extensions)
}

// Open each path component relative to an already-open directory descriptor.
// Never resolve symlinks or reopen a checked name by an ambient host path.
const workspaceDirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

func openWorkspaceRoot(name string) (int, error) {
	if !filepath.IsAbs(name) || filepath.Clean(name) != name {
		return -1, fmt.Errorf("workspace root must be canonical and absolute")
	}
	fd, err := unix.Open("/", workspaceDirFlags, 0)
	if err != nil {
		return -1, err
	}
	if name == "/" {
		if err := validateWorkspaceAcquisitionDirectory(fd); err != nil {
			unix.Close(fd)
			return -1, err
		}
		return fd, nil
	}
	for _, part := range strings.Split(strings.TrimPrefix(name, "/"), "/") {
		if err := validateWorkspaceAcquisitionAncestor(fd); err != nil {
			unix.Close(fd)
			return -1, err
		}
		child, err := unix.Openat(fd, part, workspaceDirFlags, 0)
		unix.Close(fd)
		if err != nil {
			return -1, err
		}
		fd = child
	}
	if err := validateWorkspaceAcquisitionDirectory(fd); err != nil {
		unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

// A dev/inode identity comes from the same validated descriptor that will
// supply data. Aliases on case-insensitive or normalization-insensitive hosts
// must not turn a source into a readable data file.
type workspaceFileIdentity struct{ dev, ino uint64 }
type workspaceAcquisitionRoles map[workspaceFileIdentity]string

func (r workspaceAcquisitionRoles) check(id workspaceFileIdentity, name string, source bool) error {
	if source {
		if _, seen := r[id]; !seen {
			r[id] = name
		}
		return nil
	}
	if original, ok := r[id]; ok {
		return fmt.Errorf("readable data %q aliases source %q", name, original)
	}
	return nil
}

func readWorkspaceFile(ctx context.Context, root int, name string, limit int) ([]byte, error) {
	return readWorkspaceFileWithIdentity(ctx, root, name, limit, nil)
}
func readWorkspaceFileWithIdentity(ctx context.Context, root int, name string, limit int, check func(workspaceFileIdentity) error) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if compiler.ValidateReadGrants([]string{name}) != nil || limit < 0 || limit > 1<<20 {
		return nil, fmt.Errorf("invalid input path or budget")
	}
	parts := strings.Split(name, "/")
	parent, err := unix.Openat(root, ".", workspaceDirFlags, 0)
	if err != nil {
		return nil, err
	}
	for _, part := range parts[:len(parts)-1] {
		if err := validateWorkspaceAcquisitionDirectory(parent); err != nil {
			unix.Close(parent)
			return nil, err
		}
		child, err := unix.Openat(parent, part, workspaceDirFlags, 0)
		unix.Close(parent)
		if err != nil {
			return nil, err
		}
		parent = child
	}
	defer unix.Close(parent)
	base := parts[len(parts)-1]
	fd, before, err := openWorkspaceRegularInput(parent, base)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), base)
	defer f.Close()
	var after unix.Stat_t
	if err := unix.Fstat(fd, &after); err != nil {
		return nil, err
	}
	if after.Mode&unix.S_IFMT != unix.S_IFREG || after.Nlink != 1 || after.Dev != before.Dev || after.Ino != before.Ino {
		return nil, fmt.Errorf("input changed while opening")
	}
	if check != nil {
		if err := check(workspaceFileIdentity{uint64(after.Dev), uint64(after.Ino)}); err != nil {
			return nil, err
		}
	}
	data, err := readWorkspaceSized(f, after.Size, limit)
	if err != nil {
		return nil, err
	}
	// Compare the same descriptor before/after, including change time.
	var final unix.Stat_t
	if err := unix.Fstat(fd, &final); err != nil || final.Mode&unix.S_IFMT != unix.S_IFREG || final.Nlink != 1 {
		return nil, fmt.Errorf("input descriptor changed while reading")
	}
	if final.Size != after.Size || final.Mtim != after.Mtim || final.Ctim != after.Ctim || final.Dev != after.Dev || final.Ino != after.Ino {
		return nil, fmt.Errorf("input changed while reading; use an immutable snapshot or expected digests")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

// The checked size plus one byte detects growth without a growing intermediate
// buffer. Short reads or extra data fail closed rather than guessing a snapshot.
func readWorkspaceSized(r io.Reader, size int64, limit int) ([]byte, error) {
	if limit < 0 || limit > 1<<20 || size < 0 || size > int64(limit) {
		return nil, fmt.Errorf("input byte limit exceeded")
	}
	data := make([]byte, int(size)+1)
	n, err := io.ReadFull(r, data)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	if int64(n) != size {
		return nil, fmt.Errorf("input changed while reading; use an immutable snapshot or expected digests")
	}
	return data[:n], nil
}

func loadWorkspaceControl(ctx context.Context, name string) ([]byte, error) {
	if !filepath.IsAbs(name) || filepath.Clean(name) != name || name == "/" {
		return nil, fmt.Errorf("control file must be a canonical absolute path")
	}
	root, err := openWorkspaceRoot(filepath.Dir(name))
	if err != nil {
		return nil, err
	}
	defer unix.Close(root)
	return readWorkspaceFile(ctx, root, filepath.Base(name), 1<<20)
}

func acquireWorkspace(ctx context.Context, root string, p workspaceCLIInput) (*compiler.WorkspaceSnapshot, error) {
	fd, err := openWorkspaceRoot(root)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	listings, inputs, err := expandWorkspaceDiscovery(ctx, fd, p)
	if err != nil {
		return nil, err
	}
	options := compiler.WorkspaceSnapshotOptions{Entry: p.entry, Sources: map[string]string{}, Inputs: map[string]string{}, ExpectedSHA256: p.expected, InputListings: listings, ExpectedListingSHA256: p.expectedListings}
	remaining, sourceRemaining := 16<<20, 8<<20
	roles := make(workspaceAcquisitionRoles, len(p.sources))
	for i, group := range [][]string{p.sources, inputs} {
		for _, name := range group {
			limit := 1 << 20
			if remaining < limit {
				limit = remaining
			}
			if i == 0 && sourceRemaining < limit {
				limit = sourceRemaining
			}
			data, err := readWorkspaceFileWithIdentity(ctx, fd, name, limit, func(id workspaceFileIdentity) error {
				return roles.check(id, name, i == 0)
			})
			if err != nil {
				return nil, fmt.Errorf("acquire %q: %w", name, err)
			}
			remaining -= len(data)
			if i == 0 {
				options.Sources[name] = string(data)
				sourceRemaining -= len(data)
			} else {
				options.Inputs[name] = string(data)
			}
		}
	}
	return compiler.SealWorkspace(options)
}

func runWorkspaceCLI(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return runWorkspaceCLIContext(ctx, args, stdin, stdout, stderr)
}

// Require explicit -- before guest arguments and reject ambiguous repeated
// runner options. The FlagSet still validates actual option values.
func validateWorkspaceCLIFlags(args []string) error {
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return nil
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			return fmt.Errorf("guest arguments require -- separator")
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		if seen[name] {
			return fmt.Errorf("specify --%s only once", name)
		}
		seen[name] = true
		switch name {
		case "approve", "trust-acquisition", "help", "h":
			if (name == "help" || name == "h") && hasValue {
				return fmt.Errorf("help does not take a value")
			}
		case "root", "manifest", "destination", "policy", "max-steps":
			if !hasValue {
				i++
				if i >= len(args) || args[i] == "--" {
					return fmt.Errorf("--%s requires a value", name)
				}
				value = args[i]
			}
			if value == "" {
				return fmt.Errorf("--%s requires a value", name)
			}
			if name == "max-steps" {
				for _, c := range value {
					if c < '0' || c > '9' {
						return fmt.Errorf("--max-steps must be a positive decimal integer")
					}
				}
			}
		default:
			return fmt.Errorf("unknown workspace option %q", name)
		}
	}
	return nil
}

// Read exactly one bounded line; no background reader survives cancellation.
// The CLI owns its input descriptor during approval. In-memory readers are
// supported for tests; arbitrary blocking Reader implementations are not.
func readWorkspaceApproval(ctx context.Context, input io.Reader, expected string) error {
	var next func() (byte, error)
	switch r := input.(type) {
	case *os.File:
		fd := int(r.Fd())
		if fd < 0 || int64(fd) > 1<<31-1 {
			return os.ErrClosed
		}
		next = func() (byte, error) {
			var b [1]byte
			for {
				if err := ctx.Err(); err != nil {
					return 0, err
				}
				fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
				n, err := unix.Poll(fds, 50)
				if errors.Is(err, unix.EINTR) {
					continue
				}
				if err != nil {
					return 0, err
				}
				if n == 0 {
					continue
				}
				if err := ctx.Err(); err != nil {
					return 0, err
				}
				if fds[0].Revents&(unix.POLLIN|unix.POLLHUP) == 0 {
					return 0, fmt.Errorf("approval input unavailable")
				}
				n, err = unix.Read(fd, b[:])
				if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) {
					continue
				}
				if err != nil {
					return 0, err
				}
				if n == 0 {
					return 0, io.EOF
				}
				return b[0], nil
			}
		}
	case *strings.Reader:
		next = r.ReadByte
	case *bytes.Reader:
		next = r.ReadByte
	case *bytes.Buffer:
		next = r.ReadByte
	default:
		return fmt.Errorf("approval requires CLI input or a bounded in-memory reader")
	}
	var line [128]byte
	for i := range line {
		if err := ctx.Err(); err != nil {
			return err
		}
		b, err := next()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("publication not approved")
		}
		line[i] = b
		if b == '\n' {
			if string(line[:i+1]) != expected {
				return fmt.Errorf("publication not approved")
			}
			return ctx.Err()
		}
	}
	return fmt.Errorf("publication not approved")
}

func runWorkspaceCLIContext(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(err error, code int) int { fmt.Fprintln(stderr, safeText(err.Error(), 1024)); return code }
	if err := validateWorkspaceCLIFlags(args); err != nil {
		return fail(err, 2)
	}
	f := flag.NewFlagSet("workspace", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	root := f.String("root", "", "")
	manifestFile := f.String("manifest", "", "")
	dest := f.String("destination", "", "")
	policyFile := f.String("policy", "", "")
	approve := f.Bool("approve", false, "")
	trustAcquisition := f.Bool("trust-acquisition", false, "")
	var maxSteps int
	f.Func("max-steps", "", func(value string) error {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > compiler.MaxRunSteps {
			return fmt.Errorf("--max-steps must be a decimal integer from 1 to %d", compiler.MaxRunSteps)
		}
		maxSteps = n
		return nil
	})
	if err := f.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fmt.Fprint(stdout, workspaceCLIHelp)
			return 0
		}
		return fail(err, 2)
	}
	if *root == "" || *manifestFile == "" || (*approve && *policyFile != "") || ((*approve || *policyFile != "") != (*dest != "")) {
		return fail(fmt.Errorf("invalid workspace options; see nutria workspace --help"), 2)
	}
	if workspaceRequiresTrustedAcquisition && !*trustAcquisition {
		return fail(fmt.Errorf("macOS workspace acquisition requires --trust-acquisition and runner-controlled directories"), 2)
	}
	// No implicit policy from guest source or data. The caller supplies it
	// explicitly; load it before guest execution and retain only its values.
	if *dest != "" {
		if err := compiler.ValidateWorkspaceDestination(*dest); err != nil {
			return fail(err, 2)
		}
	}
	var policy compiler.WorkspacePublicationPolicy
	if *policyFile != "" {
		data, err := loadWorkspaceControl(ctx, *policyFile)
		if err != nil {
			return fail(err, 2)
		}
		policy, err = parseWorkspacePolicy(data)
		if err != nil {
			return fail(err, 2)
		}
		if policy.Destination != *dest {
			return fail(fmt.Errorf("destination differs from publication policy"), 2)
		}
	}
	data, err := loadWorkspaceControl(ctx, *manifestFile)
	if err != nil {
		return fail(err, 2)
	}
	input, err := parseWorkspaceInput(data)
	if err != nil {
		return fail(err, 2)
	}
	snapshot, err := acquireWorkspace(ctx, *root, input)
	if err != nil {
		return fail(err, 2)
	}
	frozen, err := compiler.RunWorkspace(ctx, snapshot, compiler.WorkspaceRunOptions{Args: f.Args(), MaxSteps: maxSteps})
	if err != nil {
		return fail(err, 1)
	}
	published := false
	if *dest != "" {
		authorize := policy.Approve
		if *approve {
			authorize = func(ctx context.Context, r compiler.WorkspacePublicationRequest) error {
				return confirmWorkspaceRequest(ctx, stdin, stderr, r)
			}
		}
		if err := compiler.PublishWorkspace(ctx, frozen, *dest, authorize); err != nil {
			return fail(err, 1)
		}
		published = true
	}
	m, digest := frozen.Manifest()
	result := struct {
		Manifest       compiler.WorkspaceManifest `json:"manifest"`
		ManifestSHA256 string                     `json:"manifest_sha256"`
		Published      bool                       `json:"published"`
		Stdout         string                     `json:"stdout"`
	}{m, digest, published, frozen.Stdout()}
	if err := json.NewEncoder(stdout).Encode(result); err != nil {
		if published {
			return fail(fmt.Errorf("publication succeeded but reporting failed: %w", err), 1)
		}
		return fail(err, 1)
	}
	return 0
}

// The preview digest only identifies output content. The displayed
// confirmation binds this exact publication request (including destination and
// parent identity) and a fresh runner nonce; previous approvals cannot replay.
func confirmWorkspaceRequest(ctx context.Context, in io.Reader, out io.Writer, r compiler.WorkspacePublicationRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	data, err := json.Marshal(struct {
		compiler.WorkspacePublicationRequest
		Nonce string
	}{r, hex.EncodeToString(nonce[:])})
	if err != nil {
		return err
	}
	// JSON escapes ASCII controls, but Unicode bidi/formatting characters
	// could reorder a terminal-rendered path. Escape every non-ASCII scalar
	// and DEL, then hash exactly the ASCII JSON that the runner sees.
	data = escapeWorkspaceApprovalJSON(data)
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if _, err := fmt.Fprintf(out, "%s\nType request SHA-256 %s to authorize publication: ", data, digest); err != nil {
		return err
	}
	return readWorkspaceApproval(ctx, in, digest+"\n")
}

// Marshal already produced valid JSON. Non-ASCII characters only occur in
// strings, so replacing each scalar with JSON Unicode escapes preserves the
// exact request. Supplementary scalars require a UTF-16 surrogate pair.
func escapeWorkspaceApprovalJSON(data []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(data))
	for _, r := range string(data) {
		if r < 0x7f {
			out.WriteByte(byte(r))
			continue
		}
		if r <= 0xffff {
			fmt.Fprintf(&out, "\\u%04x", r)
			continue
		}
		hi, lo := utf16.EncodeRune(r)
		fmt.Fprintf(&out, "\\u%04x\\u%04x", hi, lo)
	}
	return out.Bytes()
}
