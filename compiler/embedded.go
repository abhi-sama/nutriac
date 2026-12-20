package compiler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// CreateFS publishes one complete new file at a validated relative slash path.
// Implementations must never overwrite or append, must return an error matching
// fs.ErrExist if the path already exists, and must not publish incomplete
// contents on failure. The adapter must enforce its own containment and any
// storage quotas and observe ctx while blocked. Use a trusted implementation.
// A successful create is published immediately; a later failed or canceled
// run does not roll it back. The host tracks outputs associated with each run.
type CreateFS interface {
	CreateFile(ctx context.Context, name, contents string) error
}

// EmbeddedOptions are scoped to a single run. A nil grant denies access.
type EmbeddedOptions struct {
	Source string
	Args   []string
	// Stdout is discarded if nil. Run does not close host-owned adapters.
	Stdout io.Writer
	// ReadFS must itself be restricted to the files the script may read.
	// A plain os.DirFS on user-controlled storage is not a confinement boundary.
	ReadFS   fs.FS
	CreateFS CreateFS
	// HTTPSHosts contains exact hosts. Wildcard grants, including "all", are not allowed.
	HTTPSHosts []string
	// Clock supplies wall time per datetime.Now call. Nil denies access.
	// Use a fixed function for replay or a trusted, nonblocking host clock.
	// The runtime cannot interrupt a blocked callback.
	Clock func() time.Time
}

type embeddedRun struct {
	ctx            context.Context
	done           <-chan struct{}
	read           fs.FS
	create         CreateFS
	createAttempts int
}

type embeddedCancellation struct{ err error }

const maxEmbeddedCreateAttempts = 128

// RunEmbedded executes a single source string, with only standard imports.
// Context cancellation is checked during execution and passed to HTTPS and
// CreateFS. It cannot interrupt a blocked ReadFS or Stdout implementation.
func RunEmbedded(ctx context.Context, options EmbeddedOptions) (err error) {
	if ctx == nil {
		return embeddedConfigError("a context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(options.HTTPSHosts) > 64 {
		return embeddedConfigError("at most 64 HTTPS hosts are allowed")
	}
	for _, host := range options.HTTPSHosts {
		if host == "all" {
			return embeddedConfigError("embedded HTTPS grants require exact hosts")
		}
	}
	policy, err := parseNetworkPolicy(options.HTTPSHosts)
	if err != nil {
		return embeddedConfigError(fmt.Sprintf("invalid embedded HTTPS grants: %v", err))
	}
	if err := checkScriptArgs(options.Args); err != nil {
		return embeddedConfigError(err.Error())
	}
	m := machine{
		out:        options.Stdout,
		scriptArgs: append([]string(nil), options.Args...),
		network:    policy,
		clock:      options.Clock,
		embedded:   &embeddedRun{ctx: ctx, done: ctx.Done(), read: options.ReadFS, create: options.CreateFS},
	}
	if m.out == nil {
		m.out = io.Discard
	}
	defer func() {
		if v := recover(); v != nil {
			if stop, ok := v.(embeddedCancellation); ok {
				err = stop.err
				return
			}
			panic(v)
		}
	}()
	defer func() {
		if d, ok := err.(*token.Diagnostic); ok && d.Code == "" {
			diagnostic := *d
			diagnostic.Code = token.EmbeddedRuntime
			err = &diagnostic
		}
	}()
	defer m.captureDiagnostic(&err)
	const filename = "embedded.nutria"
	at := token.Pos{File: filename, Line: 1, Column: 1}
	if len(options.Source) > sourceLimit {
		m.fail(at, "embedded source exceeds %d byte limit", sourceLimit)
	}
	if !utf8.ValidString(options.Source) {
		m.fail(at, "embedded source must be valid UTF-8")
	}
	file, err := Parse(filename, options.Source)
	if err != nil {
		if d, ok := err.(*token.Diagnostic); ok && d.Code == "" {
			diagnostic := *d
			diagnostic.Code = token.Unexpected
			return &diagnostic
		}
		return err
	}
	pkg := &module{name: file.Package.Text, funcs: make(map[string]*function)}
	if pkg.name != "main" {
		m.fail(file.Package.At, "entry package must be named main")
	}
	m.linkPackage(pkg, []*ast.Program{file}, "")
	entry := m.mainEntry(pkg, at)
	m.call(entry, entry.decl.Name.At, nil)
	return ctx.Err()
}

func embeddedConfigError(message string) error {
	return &token.Diagnostic{Code: token.InvalidEmbedConfig, Message: "nutria: " + message}
}

func failEmbedded(at token.Pos, code, message string) {
	panic(&token.Diagnostic{At: at, Code: code, Message: message})
}

func (m *machine) embeddedPath(at token.Pos, path string) {
	if len(path) > 4096 {
		m.fail(at, "embedded path exceeds 4096 bytes")
	}
	m.relativeParts(path, at)
	if !fs.ValidPath(path) {
		m.fail(at, "expected a valid UTF-8 embedded relative path")
	}
}

func (m *machine) openEmbeddedFile(at token.Pos, path string, sizeLimit int64) io.ReadCloser {
	m.embeddedPath(at, path)
	if m.embedded.read == nil {
		failEmbedded(at, token.EmbeddedDenied, "the Go host did not grant filesystem read access")
	}
	m.charge(at, 1)
	f, err := m.embedded.read.Open(path)
	if err != nil {
		failFile("cannot open", path, err)
	}
	owned := true
	defer func() {
		if owned {
			f.Close()
		}
	}()
	info, err := f.Stat()
	if err != nil {
		failFile("cannot inspect", path, err)
	}
	if !info.Mode().IsRegular() {
		failInput("io_error", "expected a regular file: %q", path)
	}
	if sizeLimit > 0 && info.Size() > sizeLimit {
		m.fail(at, "file exceeds %d byte limit: %s", sizeLimit, path)
	}
	owned = false
	return f
}

func (m *machine) tryCreateText(at token.Pos, args []any) any {
	if len(args) != 2 {
		m.fail(at, "text.TryCreate expects a String path and String contents")
	}
	path, pathOK := args[0].(string)
	contents, contentOK := args[1].(string)
	if !pathOK || !contentOK {
		m.fail(at, "text.TryCreate expects a String path and String contents")
	}
	if m.embedded == nil || m.embedded.create == nil {
		if m.embedded != nil {
			failEmbedded(at, token.EmbeddedDenied, "text.TryCreate: the Go host did not grant filesystem create access")
		}
		m.fail(at, "text.TryCreate: the Go host did not grant filesystem create access")
	}
	m.embeddedPath(at, path)
	if len(contents) > sourceLimit {
		m.fail(at, "text.TryCreate contents exceed 1 MiB")
	}
	if !utf8.ValidString(contents) {
		m.fail(at, "text.TryCreate contents must be valid UTF-8")
	}
	if m.embedded.createAttempts >= maxEmbeddedCreateAttempts {
		m.fail(at, "text.TryCreate: create attempt limit exceeded")
	}
	m.charge(at, 1+(len(contents)+15)/16)
	m.embedded.createAttempts++
	return captureInput(func() any {
		err := m.embedded.create.CreateFile(m.embedded.ctx, path, contents)
		switch {
		case err == nil:
			return true
		case errors.Is(err, fs.ErrExist):
			failInput("already_exists", "destination already exists: %q", path)
		default:
			failFile("cannot create", path, err)
		}
		return nil
	})
}
