# Nutria diagnostics

Nutria stops at the first fatal error. CLI diagnostics go to stderr and
the exit status is 1. Successful program output stays on stdout. Invalid
CLI flags or usage are separate from language diagnostics and use status 2.

For humans, the default shows the file, line, column, code, and message.
When the failing source line was loaded, Nutria renders a bounded excerpt
and caret range, with at most one hint. Color defaults to auto (terminal
stderr); `--color=always` or `--color=never` overrides it. A nonempty
`NO_COLOR` or `TERM=dumb` disables auto color. The position and caret
remain meaningful without color. Tabs use four-column stops; visual
width approximates wide and combining Unicode characters.

For tools and agents, use:

```sh
nutria --diagnostic-format=json main.nutria
```

There is one JSON object per fatal diagnostic, on one stderr line.
`code` and `message` are always included. When known, `file` is relative to
the current directory if it is beneath it, otherwise absolute. The span
`[startLine,startColumn,endLine,endColumn]` uses one-based lines and
Unicode code-point columns, with an exclusive end. A zero-width span is
a point (for example, end of file or an indirect call without individual
argument source spans). `hint` is optional. `details` is an optional array of
strings, used by `test.EqualAll` to list up to 100 mismatches and count any
remaining ones. Do not parse message wording to classify an error. The JSON omits ANSI, source excerpts, and tracebacks.

| Code | Meaning |
| --- | --- |
| N1001 | Unexpected token or character |
| N2001 | Undefined name, including a missing or private package member used as a value or call target |
| N2002 | Unknown match type or unreachable case |
| N2005 | A local binding would shadow an import alias |
| N2006 | Invalid enum declaration or reference, incomplete enum match, or cross-enum equality |
| N2007 | A test block tries to return a value |
| N2008 | The entry function `Main` declares a return contract or tries to return a value |
| N2009 | A record literal omits a required field or repeats a field |
| N2010 | Invalid capabilities file, incompatible capability options, or a file read grant that names a directory (CLI exit status 2) |
| N2011 | Invalid or oversized exhaustive property domain or product |
| N2012 | Cannot resolve an imported package |
| N3001 | Argument contract mismatch |
| N3002 | Index out of bounds |
| N3008 | Invalid random-number call or system entropy unavailable |
| N3009 | Invalid regular expression, call, or regex resource limit |
| N3010 | Invalid text split arguments or resource limit |
| N3011 | Invalid whitespace trim argument or input limit |
| N3012 | Invalid text join arguments, item type, or output limit |
| N3013 | Standard input is unavailable, already in use, or could not supply the requested line |
| N3024 | Native script data read denied or unsupported |
| N3025 | Wrong argument count for a Nutria function, method, or checked builtin |
| N3026 | Record has no such field or method |
| N3027 | Arithmetic operator does not accept these operand types |
| N3028 | Return contract mismatch or missing return value |
| N3029 | Result discarded by a bare expression statement |
| N3030 | A record update base does not belong to the named record declaration |
| N3031 | A condition, Boolean operator, or `Len` receives an unsupported value type |
| N3032 | An invalid datetime operation or timestamp |
| N3033 | The current run does not grant wall-clock access |
| N3034 | Execution exceeded the configured step limit |
| N3035 | Division or remainder by zero, including `/=` and `%=` |
| N3036 | `text.TryCreate` lacks an exact native create grant or its path is unsafe |
| N3038 | Invalid Unicode code-point conversion argument |
| N3039 | Invalid Result failure code |
| N3040 | `==` or `!=` with a Result as an operand |
| N3041 | Invalid syntax, Unicode or duplicate key in an experimental strict JSON document |
| N3042 | Experimental JSON document byte, token or nesting limit exceeded |
| N3043 | Experimental typed JSON data does not match its target contract |
| N3044 | Unsupported or unresolved experimental typed JSON contract/profile |
| N4001 | Program reported failure with `cli.Fail` |
| N5002 | An HTTP call has no fixture for that exact URL in the current test |
| N5003 | Required property input did not reach a test assertion |
| N0000 | Other error without a dedicated code yet |

A direct contract mismatch marks the argument expression. An index error
marks the index expression. An undefined name receives a spelling hint
only when there is a single nearby name; Nutria does not apply edits.
An unknown package export gets the same kind of hint, drawn only from the names that package exports.
Where a member is read from the unknown name, as in `lib.Colr.Red`, only exported enum names are suggested, and otherwise only exported functions.

[`nutria doc`](doc.md) reports N2001 for an unknown export and N2012 for an unknown package, without a file or span.

For example, both `nutria check` and normal execution mark `Push` in `list.Push([], 1)` when `list` does not export it.
For native script runs, set `--max-steps=N` before the script path to adjust the step limit up to 10,000,000.
The [Go embedding API](../../examples/go_embed/README.md) retains its own runtime, access and step-limit codes.

## Hints for Go and Python forms

`else if` is not Nutria syntax, so the hint names `elseif`.

An unresolved import of a familiar Go or Python standard package, such as `os/exec` or `strings`, says that no such standard package exists.
It also names the closest Nutria package when one does the same job.
The list is short and matches whole paths only.
A local package may use any of those names.
There is no hint when the first segment of the path exists under the import root.

## Size check

Actual CLI stderr bytes for four small fixtures with relative
`main.nutria` paths; includes the final newline. These are byte counts,
not model token counts.

| Example | Human (no color) | JSON Lines |
| --- | ---: | ---: |
| Unexpected token | 121 | 101 |
| Undefined name (with hint) | 142 | 123 |
| Argument contract | 141 | 111 |
| Index out of bounds | 144 | 107 |

Absolute paths or longer messages can make a record larger, and token
counts depend on the model. Agents can open the reported range when needed.
