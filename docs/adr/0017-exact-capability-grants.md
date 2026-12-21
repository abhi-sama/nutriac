# ADR-0017: Explicit exact capability grants and strict policy loading

**Status:** Accepted (PR #35 and clock capability follow-up)

## Context

Script environments need host access for useful I/O without granting broad,
ambient access. Combining independently specified permission sources can make
a program's actual authority hard to predict or audit.

## Decision

Default deny. Use either explicit CLI grants or an explicitly selected strict
JSON policy file, not both. Resolve exact file grants relative to the script
location; HTTPS policy grants name exact hosts and methods, with GET in this
version. Environment grants name variables; clock access is separately explicit.
Reject unknown keys, duplicate keys, unsupported versions and invalid grants
as a whole before executing the script. Denied access is fatal; ordinary
recoverable input failures remain Results. Keep runner-provided host adapters
separate from language behavior and avoid leaking credentials/query values in
diagnostics.

## Alternatives considered

Automatic policy discovery, recursive broad filesystem grants, and merging
flags into the policy file. These add ambient authority or surprising precedence.
Capabilities are explicit execution permissions, not inferred effect labels.

## Consequences and evidence

Strict parsing and pre-execution validation make reviews predictable; granting
many distinct files is more explicit and potentially verbose. The initial policy
model intentionally does not generalize to unrestricted filesystem or network
access. Capability controls do not themselves constitute a hostile-code sandbox.
No performance claim is made for the policy design.

## References

[PR #35](https://github.com/nutria-lang/nutriac/pull/35), [PR #44](https://github.com/nutria-lang/nutriac/pull/44),
[network reference](../language/network.md), [runtime reference](../language/runtime.md).
