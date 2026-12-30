# Experimental sealed workspace

Build with `-tags nutria_experimental_workspace`. Ordinary builds do not include this experiment. The opt-in CLI is described below. The runner supplies source and input bytes; it must acquire those bytes safely and may provide a complete map of expected SHA-256 digests. Do not pass a live `fs.FS` or callbacks to guest execution. Sealing and in-memory execution are separate from host publication, which is supported only on **Linux and macOS**; the final call in this example requires one of those platforms.

```go
snapshot, err := nutria.SealWorkspace(nutria.WorkspaceSnapshotOptions{
    Entry: "main.nutria",
    Sources: map[string]string{"main.nutria": `pkg main
import (io/workspace, io/text, core/result, os/cli)
fun Main() {
    let contents = text.Load("message.txt")
    let r = workspace.TryCreate("message.txt", contents)
    if !result.Ok(r) { cli.Fail(result.Code(r)) }
}`},
    Inputs: map[string]string{"message.txt": "From the immutable snapshot"},
})
if err != nil { return err }
frozen, err := nutria.RunWorkspace(ctx, snapshot, nutria.WorkspaceRunOptions{})
if err != nil { return err }
manifest, identity := frozen.Manifest()
// Inspect manifest + identity. Publication is a separate runner operation.
_ = manifest
_ = identity
policy := nutria.WorkspacePublicationPolicy{
    Destination: "/trusted/canonical/parent/dist",
    MaxFiles: 1, MaxBytes: 1024, MaxDirectories: 0,
    Extensions: []string{".txt"},
}
return nutria.PublishWorkspace(ctx, frozen, policy.Destination, policy.Approve)
```

`PublishWorkspace` must receive a trusted runner's approver; it refuses an already-existing destination. An explicit post-run approval callback can inspect the versioned request manifest, destination and identity and return an error to refuse. Never obtain the approver from guest code. Positive file/byte caps and a nonempty extension list are required; a zero directory cap permits flat output only. The runner must prevent parent/ancestor moves through publication commit: atomic rename targets the approved directory descriptor. From staging creation through rename or failure cleanup, the runner must give the publisher exclusive control of the staging entry and its descendants, including excluding concurrent staging maintenance. The source identity check and name-based rename do not form one atomic operation. Extensions must be 2–32 lowercase ASCII bytes including the leading dot.

| API | Success value | Representative recoverable conflicts |
| --- | --- | --- |
| `workspace.TryCreate(path, contents)` | Bool true | `already_exists`, `not_found`, `not_directory` |
| `workspace.TryWrite(path, contents)` | Bool true | `not_found`, `not_file` |
| `workspace.TryMkdir(path)` | Bool true | `already_exists`, `not_found`, `not_directory` |
| `workspace.TryRead(path)` | String | `not_found`, `not_file` |
| `workspace.TryList(path)` | List of `(name, isDirectory)` tuples | `not_found`, `not_directory` |
| `workspace.TryRename(from, to)` | Bool true | `already_exists`, `not_found`, `not_directory`, `invalid_move` |
| `workspace.TryRemove(path)` | Bool true | `not_found`, `not_empty` |

List the virtual root with `TryList("")`; other operations require an exact nonempty output path. Source/data inputs are always separate and immutable. Each sealed input open reserves one extra step per 16 bytes (rounded up) before any read; line streams reserve the full known size each traversal even when ending early. Create/write reserve step and byte allowances before UTF-8 scanning, and list, rename and directory removal scans charge every inspected path (including unrelated paths before early conflict exits). Invalid path/argument, denied authority and resource exhaustion fail the run. Publication checks cancellation immediately before the atomic rename; cancellation racing the syscall does not undo a successful commit. See [ADR 0053](../adr/0053-sealed-virtual-workspaces.md) for quotas, threat model and publication guarantees.

## Experimental CLI (Linux and macOS)

The same experiment can be used without writing a Go runner. Build it explicitly:
```sh
go build -tags nutria_experimental_workspace -o nutria-workspace ./cmd/nutria
```

A **runner-owned** version-1 input manifest selects exact source and data files
relative to the root; it is not a guest file-discovery or capability-policy
format. For example, `workspace-inputs.json`:

```json
{
  "version": 1,
  "entry": "main.nutria",
  "sources": ["main.nutria", "pages.nutria"],
  "inputs": ["content/welcome.md", "style.css"]
}
```

Use canonical absolute root, control-file and destination paths (on macOS, `pwd -P` instead of a symlinked
directory name). Source and data paths are bounded, slash-relative, distinct,
and may not name symlinks, hard-linked files, directories or special files.
The runner opens the root and each directory component without following
links, opens each selected regular file relative to its parent descriptor,
and bounds the read before sealing. It rejects observed changes during
acquisition. On Linux, the runner pins each final object with `O_PATH`,
validates its regular-file type and reopens that exact object via kernel
procfs; missing procfs fails closed. On macOS, where that mechanism is not
available, **`--trust-acquisition` is required**: the trusted runner must
prevent untrusted replacement of acquisition directory entries and ancestor
names throughout acquisition, including through ACLs or other same-privilege
processes. Every opened absolute-path ancestor must be runner/root-owned and not group/world writable, except trusted sticky ancestors such as /private/tmp. The selected root and acquisition descendants cannot be group/world writable even if sticky. These checks do not prove exclusive control. This flag is an
explicit runner assertion, not a guest capability or a guarantee against a
hostile writer with the runner's own privileges. Linux accepts the flag
without relaxing its pinned-object checks. For a coherent trusted revision, use an immutable source or
provide `"expected_sha256": {"main.nutria": "...", ...}` covering **every**
selected source and input, with full lowercase 64-hex-digit digests. Never
generate those expected digests from untrusted storage as a substitute for
trusted revision identity. Acquisition is not itself an atomic filesystem
snapshot; the guest sees only the sealed bytes after acquisition.

Preview is non-publishing:

```sh
ROOT="$(pwd -P)"
./nutria-workspace workspace --root "$ROOT" --manifest "$ROOT/workspace-inputs.json" --trust-acquisition
```

The command reports one JSON object containing `manifest`, `manifest_sha256`,
`published` (false), and the successful guest's captured `stdout` as data.
Guest arguments follow an explicit `--`; `--max-steps` may lower or explicitly
set the bounded run budget. No live capability flags are accepted.

For direct publication, the destination must be fresh. In interactive mode,
the runner displays the exact validated publication request (including the
manifest, destination, and parent identity) and waits for the operator to
type the displayed request SHA-256 followed by Enter. The digest covers the exact ASCII-escaped JSON request line (excluding its newline), including the fresh runner nonce, destination, parent identity and frozen manifest. Non-ASCII characters and DEL are escaped so the terminal cannot visually reorder or hide any path component using Unicode formatting characters. A preview manifest digest or earlier request response cannot authorize a new publication. EOF, a different digest,
an oversized reply, cancellation or invalid output denies publication. The
runner must own its approval input descriptor while waiting; cancellation stops
reading without consuming later operations' input. No
approval occurs implicitly through guest stdout or a guest-provided policy.

```sh
./nutria-workspace workspace --root "$ROOT" --manifest "$ROOT/workspace-inputs.json" --trust-acquisition \
  --destination "$ROOT/dist" --approve
```

For unattended CI, explicitly supply a trusted policy file, e.g.
`workspace-publish.json` (replace the destination with your actual canonical
absolute path):

```json
{
  "version": 1,
  "destination": "/trusted/project/dist",
  "max_files": 250,
  "max_bytes": 1048576,
  "max_directories": 8,
  "extensions": [".html", ".css", ".svg", ".xml"]
}
```

```sh
./nutria-workspace workspace --root "$ROOT" --manifest "$ROOT/workspace-inputs.json" --trust-acquisition \
  --destination "$ROOT/dist" --policy "$ROOT/workspace-publish.json"
```

Both the flag and policy must select the exact destination. Malformed extensions and destination syntax are rejected before guest execution. The policy may also
pin `expected_program` and `expected_input_snapshot` to the exact SHA-256
identities. Require a trusted policy, trusted destination parent and serialized
ancestor/staging maintenance as described above. This is not a defense against
a process that can modify the trusted runner's policy or memory. Preview does
not create an approval artifact: a subsequent invocation acquires and executes
again, validates the newly frozen result and requests fresh authorization. The
CLI does not persist or restore arbitrary artifacts, permit guest enumeration
of live directories, overwrite a destination or change ordinary CLI capability semantics. SIGINT and
SIGTERM cancel the operation at context checkpoints; a committed rename is
not undone. A very restrictive process umask may prevent opening private staging directories; publication fails closed rather than changing the process umask. Like the Go publisher, it does not promise crash recovery from
SIGKILL or power loss.

If publication commits but writing the JSON report fails, the CLI returns a nonzero status and reports that publication succeeded but reporting failed. A committed tree is not rolled back; a missing report or nonzero status is not evidence that a fresh destination is still available. Inspect the destination and verify the expected contents before deciding how to recover. Preview reporting failures never publish.

## Sealed file discovery (experimental, #162)

Directory discovery is **runner-side acquisition**, not a live filesystem
operation. The runner may explicitly select a nonempty relative directory and a
case-sensitive, slash-free basename pattern in the CLI's version-1 manifest:

```json
{
  "version": 1,
  "entry": "main.nutria",
  "sources": ["main.nutria", "pages.nutria"],
  "inputs": ["site.json", "style.css"],
  "discover": [
    {"directory": "content", "pattern": "*.md", "read": true}
  ]
}
```

The guest can use it without a handwritten filename manifest:

```nutria
pkg main
import (io/workspace, io/text)

fun Main() {
    for name := workspace.ListInputs("content") {
        Println(text.Load(name))
    }
}
```

`workspace.ListInputs(dir)` returns a fresh List of exact script-root-relative
file names, sorted by UTF-8 byte order. It accepts only directories explicitly
sealed for listing; selecting an empty directory returns an empty List. An
unauthorized directory, invalid path or exhausted operation/step budget is
fatal. Editing the returned List does not change the snapshot. It never
enumerates the mutable output tree or the host. Existing `workspace.TryList`
continues to list private **output** directories.

A discovery rule without `read` (or with `"read": false`) exposes names only,
not file contents; existing exact `inputs` may separately authorize selected
files. `"read": true` explicitly expands data-read authority to matching
regular files, with the same existing per-file, total byte and count limits.
Explicit inputs and discovered reads of the same exact file are deduplicated;
a discovered read cannot replace a source grant. The native runner compares the opened device/inode identities before reading data, rejecting aliases of sealed sources even when the filesystem accepts another spelling. Adding a matching post
before a later invocation changes that invocation's sealed input set without
editing capability declarations. Changes after acquisition cannot influence the
running script.

V1 is intentionally non-recursive, does not allow listing the ambient root,
and accepts one pattern per exact directory. Patterns use Go `path.Match`
basename wildcard syntax (`*`, `?`, character classes), up to 128 bytes, with
no slash, backslash, colon or NUL. As with Go path.Match, leading-dot names
can match wildcard patterns; choose a narrower rule if they should not be exposed.
Each selected directory is opened by the
trusted runner with descriptor-relative no-follow checks. The runner scans at
most 4,096 immediate names across at most 64 directories, including nonmatches;
the snapshot retains at most 512 listed names, each at most 1,024 bytes.
Missing directories, matching nonregular entries (including directories,
symlinks, hard links and FIFOs), or exhausted limits fail before guest
execution rather than silently returning a partial listing. Unmatched names
are not visible to the guest. Directory metadata is checked before and after
enumeration; acquisition is not an atomic host snapshot, and the existing
trusted acquisition requirements still apply.

For a pinned build, `expected_sha256` must cover every actual source and data
file including discovered reads; if listing metadata is present, also supply
`expected_listing_sha256` covering every selected directory. Each listing
digest uses the shared `nutria.WorkspaceListingDigest` canonical encoder: SHA-256 of the Go JSON encoding of the sorted exact path array
(an empty listing encodes as `[]`). A trusted runner may pin listing metadata
independently, but those digests are not a substitute for pinning input bytes.
Neither extra nor missing entries are silently accepted.

Go embedding supports `WorkspaceSnapshotOptions.InputListings` (map from
exact directory to immediate root-relative file names) independently of
`Inputs`. `ExpectedListingSHA256` enables complete metadata verification.
The snapshot manifest exposes one `kind: "listing"` entry per directory,
including the encoded array's length and SHA-256; the entire snapshot identity
binds both file bytes and listing grants. Snapshots with no listing grants
retain the original identity format. No live enumeration capability is added
to ordinary native invocations, the legacy embedding API or Playground.
