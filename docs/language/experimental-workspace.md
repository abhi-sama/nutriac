# Experimental sealed workspace (Go API)

Build with `-tags nutria_experimental_workspace`. This experiment does not change ordinary `nutria` CLI behavior. The runner supplies source and input bytes; it must acquire those bytes safely and may provide a complete map of expected SHA-256 digests. Do not pass a live `fs.FS` or callbacks to guest execution. Sealing and in-memory execution are separate from host publication, which is supported only on **Linux and macOS**; the final call in this example requires one of those platforms.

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

List the virtual root with `TryList("")`; other operations require an exact nonempty output path. Source/data inputs are always separate and immutable. Each sealed input open reserves one extra step per 16 bytes (rounded up) before any read; line streams reserve the full known size each traversal even when ending early. Create/write reserve step and byte allowances before UTF-8 scanning, and list traversal charges every inspected path. Invalid path/argument, denied authority and resource exhaustion fail the run. Publication checks cancellation immediately before the atomic rename; cancellation racing the syscall does not undo a successful commit. See [ADR 0053](../adr/0053-sealed-virtual-workspaces.md) for quotas, threat model and publication guarantees.
