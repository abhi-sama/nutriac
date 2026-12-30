# First-class check command (#171)

The canonical `nutria check` and compatibility `nutria --check` use the same checker and option parser. No changes to analysis rules, diagnostics, or script evaluation. The new command does not register a flag that can turn checking off, even if supplied accidentally. No new runtime feature or size allowance. A shared repeatable-string flag value replaces duplicate grant closures; policy and grant parity tests preserve slice defaults, occurrence order, and validation.

Apple M1, Go 1.27.4, five alternating cohorts of twelve fresh CLI processes, including process startup. Same synthetic program: 200 contracted functions `F000` to `F199`, each returning its integer argument plus the function index, and `Main` calling F199. All checks returned zero with no stdout or stderr. Base is the signed v0.57.0 release binary; candidate is the local implementation (devel). Timing variation is not evidence of a checker speedup.

| Mode | Median ms/process |
|---|---:|
| v0.57.0 legacy | 6.028 |
| Candidate legacy | 6.065 |
| Candidate command | 6.814 |

| Sample | v0.57.0 legacy ms | Candidate legacy ms | Candidate command ms |
|---:|---:|---:|---:|
| 1 | 9.420 | 44.250 | 9.690 |
| 2 | 6.081 | 6.173 | 7.044 |
| 3 | 5.857 | 5.874 | 5.922 |
| 4 | 5.916 | 5.872 | 5.864 |
| 5 | 6.028 | 6.065 | 6.814 |

The CLI tests compare status, stdout, text and NDJSON diagnostics, check-only test-body behavior, colors and policy validation. Both forms retain the existing one-entry-file contract. `check --check=false` and other execution-only flags are rejected.
