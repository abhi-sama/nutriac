# Run Nutria from Go (prototype)

From the repository root:

```sh
go run ./examples/go_embed
go test ./... -run Embedded
```

The Go host loads the existing word-frequency source and explicitly supplies
one input file, `excerpt.txt`. The script and its output are unchanged. An
agent would supply the source and arguments to the host, never the grants.

- **Source:** `nutria.Run(ctx, nutria.RunOptions{...})` executes one string.
  Only standard-library imports resolve. No working-directory or sibling
  discovery, even when the host supplies a filesystem for script data.
- **Read:** `ReadFS` is a trusted, host-restricted `io/fs.FS`. It serves
  `text.Load`, `text.TryLoad`, `text.Lines`, `text.TryLines`, `json.Load`
  and `json.TryLoad`. No grant stops at the call site. An omitted file on a
  granted filesystem is ordinary `not_found`, with no host fallback. The
  prototype does not expose directory listing or creation. Do not use plain
  `os.DirFS` as a containment boundary for storage with untrusted symlinks.
- **Create:** Only `text.TryCreate(path, contents)` can create files, and only
  with `CreateFS`. It returns `ok(true)` or a recoverable `err` (for example,
  `already_exists`). The Go adapter implements
  `CreateFile(context.Context, string, string) error`: publish the whole
  file if absent, leave any existing target untouched, and return
  `fs.ErrExist` (or a wrapped error) on collisions. The runtime does not
  provide a disk adapter. The adapter owns containment, atomic publication,
  and durable storage semantics. A create grant does not grant read access
  or permission to append or overwrite.
- **HTTPS:** `HTTPSHosts` lists exact hosts for `http.TryGetJSON` (import
  `net/http`). There is no wildcard, no HTTP, and no redirect following.
  Default is no network. Existing public destination checks and response
  limits remain in force.
- **Limits:** Normal execution, output, and input bounds still apply. Output
  creation allows at most 128 attempts per run and 1 MiB of valid UTF-8 per
  attempt. There is no ambient stdin, environment or system seed.
  Cancellation covers the interpreter, HTTPS and cooperating create adapters;
  it cannot interrupt an arbitrary blocking `ReadFS` or `Stdout`.

This is a capability boundary inside the Go process, not process or
tenant isolation. Host adapters are trusted and must enforce their own
containment, concurrency and resource limits.
