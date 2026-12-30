# First-class check command (#171)

The canonical `nutria check` and compatibility `nutria --check` use the same checker and option parser. No changes to analysis rules, diagnostics, or script evaluation. The new command does not register a flag that can turn checking off, even if supplied accidentally. No new runtime feature or size allowance.

Apple M1, Go 1.27.4, five alternating cohorts of twelve fresh CLI processes, including process startup. Same synthetic program: 200 contracted functions `F000` to `F199`, each returning its integer argument plus the function index, and `Main` calling F199. All checks returned zero with no stdout or stderr. Base is the signed v0.57.0 release binary; candidate is the local implementation (devel). Timing variation is not evidence of a checker speedup.

| Mode | Median ms/process |
|---|---:|
| v0.57.0 legacy | 6.582 |
| Candidate legacy | 6.473 |
| Candidate command | 6.112 |

| Sample | v0.57.0 legacy ms | Candidate legacy ms | Candidate command ms |
|---:|---:|---:|---:|
| 1 | 7.948 | 6.656 | 6.881 |
| 2 | 6.616 | 6.959 | 7.090 |
| 3 | 6.582 | 6.473 | 6.112 |
| 4 | 5.966 | 5.945 | 6.066 |
| 5 | 5.936 | 6.112 | 5.840 |

The CLI tests compare status, stdout, text and NDJSON diagnostics, check-only test-body behavior, colors and policy validation. Both forms retain the existing one-entry-file contract. `check --check=false` and other execution-only flags are rejected.
