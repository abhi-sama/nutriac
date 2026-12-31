# Nutria runtime and language reference

Nutria is dynamically typed. These checks catch specific failures; they
are not a substitute for a static type system or a sandbox for hostile code.

Run [`nutria doc`](doc.md) to look up one package or function from the terminal.
The native CLI also supports [source-only effect inspection](effects.md).
This summarizes possible effects; it does not grant access or replace
runtime capability checks. [Collection transforms](experimental-parallel.md)
are available in standard builds. Sequential Map/Filter work in all
runtimes; explicit ParallelMap/ParallelFilter are available to native
scripts, with guarded sequential fallback in the browser and WASI.
Go embedding and REPL reject explicit parallel requests.

## Host access by runtime

| Capability | Native CLI | Embedded in Go | Browser Playground |
| --- | --- | --- | --- |
| Read data files | Exact-file `--allow-read=PATH` grants | Host supplies a restricted `ReadFS` | Only files supplied to the Playground's virtual filesystem |
| Create files | Exact new-file `--allow-create=PATH` grant (Linux/macOS) | `text.TryCreate` with host-supplied `CreateFS` | No script file creation |
| HTTPS JSON | `--allow-net=HOST` or `--allow-net=all` | Exact host names in `HTTPSHosts` | No live network access |
| Host environment | Exact-name `--allow-env=NAME` grants | Not exposed by the embedding API | Not available |
| Go host callbacks | Not available | [Exact per-run host grants](host-adapters.md) | Not available |
| Wall-clock time | `--allow-clock` or `clock.read` policy grant | Host supplies a `Clock` callback | Not available |

Go callers using `compiler.RunWithOptions` with a non-nil `AllowCreate` slice
also select explicit read authorization: supplying no `AllowRead` grants denies
all runtime data reads. Legacy callers that omit both options retain their existing behavior.

For native CLI runs, a [capabilities file](#cli-capabilities-file) can supply
exact file reads and creations, HTTPS, environment reads, and wall-clock grants instead of command-line grant flags.
Native source and local imports are loaded separately from runtime data.
The interpreter has no subprocess execution API.

## CLI capabilities file

Pass a runner-owned JSON file before the script filename:

```sh
nutria --capabilities=ci/report.json tools/report.nutria
```

`--caps=FILE` is shorthand for `--capabilities=FILE`. Specify only one of
them, and only once.

```json
{
  "version": 1,
  "fs": { "read": ["inputs/findings.json"], "create": ["out.json"] },
  "net": { "https": [{ "host": "api.github.com", "methods": ["GET"] }] },
  "env": { "read": ["CI"] },
  "clock": { "read": false }
}
```

The runner explicitly selects the policy; Nutria never searches for one.
Resolve the policy filename from the caller's working directory. Resolve
`fs.read` and `fs.create` paths from the script directory, exactly as with `--allow-read` and `--allow-create`;
the example grants `tools/inputs/findings.json`. Reading the policy as
configuration does not make it a data file the script can read.
An `fs.read` entry naming an existing directory is a policy error on Linux and macOS, including in `nutria check`.

Each HTTPS rule requires one exact host and an explicit `["GET"]`;
all paths on that host are in scope, subject to the existing HTTPS
destination and response limits. There is no `all`, wildcard, URL path
rule, or other HTTP method in policy version 1. Environment names are
listed without their values. `clock.read` must be a Boolean; omitted or
false leaves the clock unavailable. Omitted sections or empty lists grant nothing.
File creation grants apply only to absent, exactly named files. Directory creation, overwriting, appending and subprocess execution are not available.

The file must contain one UTF-8 JSON object, at most 64 KiB, with integer
`"version": 1`. Unknown fields, duplicate keys, and malformed or unsupported
grants reject the entire invocation before the script runs. Do not combine
`--capabilities` with `--allow-read`, `--allow-create`, `--allow-net`, `--allow-env`, or `--allow-clock`.
`nutria check --capabilities=FILE` validates the configuration and checks the
script without using any grants. A policy error exits with status 2
(`N2010`). The flag is not available in the REPL, `test`, or `fmt`.

A missing grant points the runner to the matching policy field, naming
the file, variable, or HTTPS host when applicable. Without a policy file,
the hint points to the matching CLI flag. Nutria does not prompt or
change permissions on its own.

The policy is not a sandbox for untrusted code. CI runners should select
a policy they trust, not one controlled by the script or an untrusted PR.

## Date and time

Use `import datetime` for explicit timestamp parsing, formatting, and
comparison. It supports named zones with a release-pinned database.
`datetime.Now()` requires a clock grant, and calendar arithmetic is not
supported. See the
[datetime reference](datetime.md) for the supported RFC 9557 subset.

## Terminal REPL

Use `nutria --repl` for a native interactive prompt with session-local
functions, records, methods, and enums. Interactive input can span multiple
lines, and supported terminals buffer bracketed paste until Enter. Piped
evaluation still uses one operation per line and displays full values within
the normal limits. This prompt is not part of the browser Playground. See
the [REPL guide](repl.md) for controls and resource limits.

## Glob matching

`glob.Compile(pattern)` and `glob.TryCompile(pattern)` compile a pattern
once. `glob.Match(compiled, path)` tests the whole path, case-sensitively.
Matching never reads the filesystem or normalizes separators, dot
segments, or case. A slash is the only path separator on every platform.

- `*` matches zero or more characters in a segment; `?` matches one.
- Classes such as `[abc]`, `[a-z]`, and `[!0-9]` also stay within a segment.
  A leading `^` may be used for negation too. A backslash escapes a
  character within a segment; write the separator `/` literally.
- Whole-segment `**` matches recursively. In `docker/**/*.txt`, it may
  match zero directory segments. A trailing `docker/**` matches
  descendants, not `docker` itself. Mixed forms such as `ab**cd` are
  invalid. Braces are literal; there is no alternation or ignore-file
  rule ordering in this API.

`nutria check` diagnoses invalid literal patterns passed to
`glob.Compile`. Use `glob.TryCompile` for input from config or a file:
malformed patterns return an `invalid_pattern` Result. Invalid argument
types, pattern complexity limits, patterns over 4 KiB, and paths over
64 KiB fail at the call site with `N3016`. Sizes are in bytes.

```nutria
pkg main
import glob

fun Main() {
    let pattern = glob.Compile("docker/**/[abc]*.txt")
    Println(glob.Match(pattern, "docker/a.txt")) // true
    Println(glob.Match(pattern, "docker/sub/b.txt")) // true
    Println(glob.Match(pattern, "docker/sub/z.txt")) // false
}
```


## Read granted files in native scripts

Running a script through the native CLI does not grant it data access to its
directory. Grant each file by its exact, case-sensitive, slash-separated name,
relative to the entry script's directory (not the shell's working directory):

```sh
nutria --allow-read=reports/input.json --allow-read=settings.json tools/main.nutria
```

This grants `tools/reports/input.json` and `tools/settings.json`. It does not
authorize sibling files or subtrees. No absolute paths, dot segments, directory
grants, globs, or symlinks in data paths are supported. Grants name paths, not
snapshots of their contents. Keep the source directory and its ancestors under
the runner's control; this is not an operating-system sandbox.

On Linux and macOS, a grant naming an existing directory fails before the script starts.
Nutria reports `N2010` and exits with status 2.
An ungranted file or a symlink stops the program with `N3024`; a granted
ordinary path that is missing is still `not_found` for recoverable APIs.
Grant flags must come before the script path. Granted native reads are
implemented on Linux and macOS; other platforms fail closed.

Source and local import loading, stdin, test-declared fixtures, the interactive
REPL, the browser Playground, and Go embedding retain their own existing
rules. The flag is for native script execution, not check or REPL mode.

## Read granted environment variables

Use `import os/env` and let the native runner grant each variable by its
exact name:

```sh
nutria --allow-env=DOCKER_INCLUDE --allow-env=BUILD_MODE scan.nutria
```

`env.Lookup(name)` returns a Result. A set value, including an empty
string, returns `ok(value)`. A granted but unset variable returns
`err("not_found", message)`. An ungranted or invalid lookup is fatal
at the call site (`N3015`). Grants are case-sensitive as written.
Only granted names are read, once at startup; later changes in the
hosting process are not visible during that run.

Names use ASCII letters or underscore first, then letters, digits, or
underscore (up to 128 bytes). A run can grant up to 64 names and snapshot
at most 64 KiB of UTF-8 values in total. Values are never included in
environment-access diagnostics. A script can still expose a value it
chooses to print, so grant only values it needs.

Tests, the REPL, and the Playground cannot read the host environment.
There is no wildcard grant, enumeration, or write API.

## Native execution step budget

A native script starts with a 1,000,000-step budget for the entire run,
including imported code. A runner can set a budget from 1 to 10,000,000
with a decimal CLI argument before the entry file:

```sh
nutria --max-steps=3000000 script.nutria
```

Steps count interpreter work, not elapsed time. If the run exceeds the
budget, it stops with a source diagnostic that reports the chosen limit.
The flag does not change file, memory, or output limits. Tests (including
fatal fixtures), check mode, the REPL, and the Playground cannot use
this override. An argument after the entry file is a script argument,
not a runtime option.

## Source, packages, and names

Source is UTF-8. The canonical extension is .nutria. Explicit .nu entry
files select legacy mode, and only sibling files of that extension are
loaded for that invocation. Files are read in lexical filename order.
A package begins with pkg and a name matching [a-z][a-z0-9_]*.
Each directory contains one package; an executable package is named main
and has exactly one `Main` function with no parameters. `Main` has no
return contract and cannot return a value, including `null`. Both
`nutria check` and execution reject violations before running the body. Bare
`return` or reaching the closing brace exits normally; use `cli.Fail` from
`os/cli` to report failure. To produce output, use `Print` or `Println`;
to compute a value, return it from a helper and use it in `Main`.
Duplicate functions and parameters are errors. Alongside imports and functions, a package can
declare records, enums, methods, and tests. There is no global initialization
or implicit execution on import.

Imports come after the package line, before functions. Use import helper,
import enc/json, import helper as H, a quoted path, or grouped imports in
parentheses. Import aliases are file-scoped. Named local paths resolve
below the entry file's directory, not against the caller's working directory.
Standard package paths such as `enc/json`, `io/text`, and `net/http` are reserved;
see the [standard library reference](https://nutrialang.org/ref/stdlib/) for API guides. Absolute paths, parent
segments, imports escaping the program root, and cycles are rejected.
Package-level functions whose names begin with an uppercase Unicode letter
are exported. Lowercase functions are private. pub is reserved.

`let name = expression` declares an initialized, reassignable local.
The name is visible after its initializer, up to the end of its block.
To group related declarations in a source block, write `let (`, then one
`name = expression` per line, then `)`. These act like consecutive
declarations in the same scope. Later initializers can use earlier names,
and the names remain in scope after the closing parenthesis. The formatter
keeps explicit groups and leaves separate declarations separate.
Ordinary `=` updates a visible local, parameter, or loop binding in the
current function. It cannot introduce a name or rebind a package symbol.
An import alias cannot be shadowed by a local declaration, parameter,
loop binding, or match binding in the importing file. If an alias is
x, choose x_ or a descriptive name for the local. Imports in sibling
files do not reserve local names in this file.
Branches have separate scopes; each loop iteration has a fresh scope.
Neither a `let` nor a loop binding may hide a visible local (including
a parameter or enclosing loop variable). Sibling blocks can reuse names.
`_` discards an assignment, initializer, parameter, or loop binding and
cannot be read. Unknown variable reads and writes are rejected before
execution, including in unreachable code. Dynamic operations such as
dictionary keys and qualified member access are still checked at runtime.

A file can also declare package-local `test "description" { ... }` blocks.
Ordinary runs and plain `nutria check` parse these blocks but do not check
their bindings or execute them. `nutria check --tests` checks them without
executing them. `nutria test` discovers blocks in the entry package, not its
imports.
See [Testing](testing.md) for fixtures, assertions, and command options.

### Compound assignment

`+=`, `-=`, `*=`, `/=`, and `%=` update an existing local, list slot, or
dictionary entry using the rules of the corresponding binary operator. They are
statements, not expressions, and never declare names or insert keys.
For example, `total += 1` increments a local, and `counts[word] += 1` updates
a count that already exists. Use an ordinary indexed assignment with
`dict.Get(counts, word, 0)` when the key might be new.

For an indexed target, the collection and index or key are evaluated once,
in that order. The old value is read before the right-hand side runs. An
invalid list index or missing dictionary key stops before the right-hand
side runs. A list index must still be valid when the replacement is written.
If the assignment fails, it writes no new value. Other effects that already
happened are not rolled back.

## Command-line arguments and failure

When running `nutria main.nutria [arg ...]`, Nutria passes all tokens after
the source path to the program, unchanged by the interpreter. Flags for
Nutria itself go before the source path. `Main()` still takes no parameters.
With `import os/cli`, `cli.Args()` returns a fresh list of argument strings,
excluding the binary name and script path. The list is empty if there were
no arguments, including at a REPL prompt. Script arguments must be UTF-8
and are limited to 1,024 strings and 64 KiB combined. Passing a path as an
argument does not give the program any additional file permissions.

`cli.Fail(message)` requires a string and stops the script with diagnostic
`N4001` on stderr and exit status 1. In a REPL it reports an input error and
returns to the prompt. It does not undo earlier effects or stdout writes.
Ordinary `Print` and `Println` still write to stdout.

## Statements and expressions

A newline or semicolon separates statements. A closing brace or end of
file can end a statement without one. Newlines may occur inside delimited
argument/collection lists and after binary operators. The opening brace
can be on the next line. Comments use // or /* ... */; block comments may
contain newlines and are not nested. Strings use double quotes with Go-style
escapes. Expression precedence, highest first: calls/selection/subscripts,
unary ! + -, then multiplication/division/remainder, addition/subtraction,
range, comparison, equality, &&, ||. The last two short-circuit and require
booleans for operands they evaluate. Conditions always require booleans.
Use if/elseif/else and return with an optional value. In addition to
`for item := items`, write `for condition` to test a boolean before each
iteration. `continue` skips the rest of the body and advances the iterator
or rechecks the condition. `break` ends the loop. Both only affect the
innermost loop in the same function and are rejected during parsing outside
a loop, including in unreachable code. They are reserved keywords.
Use `for true` for an open-ended loop subject to the same execution budget.
There are no labels, bare `for {}`, or three-part loops.

A function without an
explicit return returns null. Calling the wrong number of arguments fails.

### Optional type contracts

Parameters and record fields accept `Int`, `Float`, `Bool`, `String`,
`List`, `Dict`, `Set`, `Tuple`, and declared record and enum names.
Named functions and record methods can use the same contracts plus
`Result` after the parameter list, with no colon.

```nutria
record Point { x: Int, y: Int }
record Segment { start: Point, end: Point }

fun MoveRight(p: Point, distance: Int) Point {
    return Point { ...p, x: p.x + distance }
}
```

`Point` means that exact declaration, not a dictionary or another record
with the same fields. An exported type from an imported package can be
qualified, such as `geometry.Point`. Collection and tuple contracts check
the outer kind only. There is no implicit conversion or element contract,
and `null` does not satisfy a named record or enum.

Contracts apply at the boundary: a parameter at function entry, a field
during record construction or update, and a return when the function returns.
A parameter can still be reassigned inside the function. `nutria check` rejects
provable record and enum mismatches at those boundaries, and catches unknown
members on a receiver whose record type is known. It also rejects provable
built-in return mismatches, bare returns, and simple definite fallthrough.
Unknown values are checked at runtime, including for indirect calls. For a
return contract, a bare `return` or reaching the closing brace without returning
a value is always an error; dynamic paths are not required to prove termination.

Required record-field cycles are rejected. For example, `record Node { next: Node }`
has no finite value. In contrast, `record Node { children: List }` can represent
a leaf with an empty list. See [Record contracts](../../examples/record_contracts).

### Numbers and operators

Numbers are checked signed 64-bit integers or finite binary64 floats.
Integer division truncates toward zero. Overflow, divide by zero, and
mixed-type arithmetic fail rather than silently wrapping or coercing.
Numeric comparisons require operands of the same type; string ordering
is lexical. Equality is defined for scalar values (different types
compare unequal). Composite values do not have implicit deep equality.

With `import math`, `math.ToFloat(n)` accepts only an `Int` and returns
a `Float` if the number is exactly representable. `math.ToInt(x)` accepts
only a whole `Float` within the signed 64-bit integer range and returns an
`Int`. Invalid argument types, fractional values, out-of-range values, and
inexact conversions stop the run with diagnostic `N3003` at the call site.
There is no implicit promotion or rounding.

Exactness applies to the stored value. For example, a decimal JSON token
can round when parsed as `Float`, before a conversion runs. Both signs of
floating-point zero convert to integer `0`, which has no sign.

Use `math.FloorToInt(x)` to round toward negative infinity,
`math.CeilToInt(x)` to round toward positive infinity, and
`math.TruncToInt(x)` to round toward zero. All three return an `Int`.
An `Int` argument passes through unchanged, including values too large
to represent exactly as a `Float`. A rounded result outside the signed
64-bit integer range stops the run with `N3003` at the call site.

`math.TryFloorToInt`, `math.TryCeilToInt`, and `math.TryTruncToInt`
return a `Result` instead. Only out-of-range numbers return an
`out_of_range` failure; a wrong type or argument count still stops
the run with `N3003`. Use `match` to handle a failure and continue.

`math.Abs(x)` returns the absolute value as the same numeric type.
For `Float`, the absolute value of `-0.0` is `0.0`. The smallest `Int`
has no representable absolute value, so `math.Abs` stops at the call site
with `N3003`. `math.TryAbs` returns a `Result` with `out_of_range` for
that value, and still stops on a wrong type or argument count.

`math.Min(a, b)` and `math.Max(a, b)` each take exactly two `Int` or two
`Float` arguments and return the same type. Mixed types are diagnosed,
not converted. For a pair of zeros with different signs, `Min` returns
`-0.0` and `Max` returns `0.0`, in either argument order.

`math.Sqrt(x)` takes exactly one `Float` and returns its square root as a
`Float`, rounded according to IEEE 754. Both signs of zero are preserved.
A negative input, wrong type, or wrong argument count stops the run with
`N3003` at the call site. Integers are not implicitly converted.
### Decimal integers and strings

With `import strconv`, `strconv.FormatInt(n)` takes an `Int` and returns
its canonical decimal string, with no padding or leading plus sign.
`strconv.ParseInt(s)` takes a string with an optional ASCII `+` or `-`
followed by one or more ASCII digits. Leading zeros are decimal:
`strconv.ParseInt("+0042")` returns `42`. Whitespace, underscores, base
prefixes, fractions, and exponents are not accepted. Parsing and formatting
preserve the full signed 64-bit range without converting through Float.

`ParseInt` stops with diagnostic `N3003` at the call site on invalid or
out-of-range input. `strconv.TryParseInt(s)` returns a `Result` instead:
`invalid_integer` for malformed text (even with an overflowing prefix),
or `out_of_range` for well-formed text outside the Int range. Wrong argument
types, wrong argument counts, and execution limits still stop the run.
Neither form trims or modifies the input.

### Decimal floats and strings

`strconv.ParseFloat(s)` and `strconv.TryParseFloat(s)` accept an optional
ASCII sign, one or more ASCII decimal digits, an optional fraction, and an
optional `e` or `E` exponent. A fraction requires digits after the dot. An
exponent accepts an optional sign and requires at least one digit. Integer
spellings such as `"9"` are accepted and still produce a `Float`.

Both APIs round like Nutria's binary64 literals, preserving signed zero,
including when tiny values round to zero. They do not trim input. Whitespace,
underscores, hexadecimal, `NaN`, `Inf`, `.5`, and `5.` are invalid.

`TryParseFloat` returns `invalid_float` for malformed text (including trailing
junk after an overflowing prefix), or `out_of_range` for overflow to infinity.
`ParseFloat` reports those failures as `N3003` at the call site. Wrong argument
counts, wrong types, input over 1 MiB, and execution limits stay fatal even
with `TryParseFloat`.

## Deterministic timestamps

The [`datetime` package](datetime.md) parses an RFC 9557 subset with an
explicit offset and an optional named zone, using release-pinned IANA
rules. It works in the CLI, the Playground, and Go embedding without
additional grants for these operations. Use `datetime.Compare`
to compare instants, `datetime.Format` to retain the input offset and
zone, and `datetime.FormatUTC` for explicit UTC output. Use the qualified
`datetime.Timestamp` contract for parameters, returns, and record fields.
Use `datetime.Between(start, end)` for an exact signed elapsed duration
and `datetime.DurationParts(duration)` for its whole seconds and signed
nanosecond remainder. Neither operation accesses the clock. The separate
`datetime.Now()` operation requires an explicit clock grant.

## Random numbers

Import `random` and create a generator with `random.New(seed)`, where
`seed` is any signed `Int`. Draw a uniform integer from `0` through
`n - 1` with `random.IntN(rng, n)`; a die roll is
`1 + random.IntN(rng, 6)`. A nonpositive or non-Int bound fails with
`N3008` at the call site before consuming any draws.

Generators are opaque values. Assignment and argument passing share the
same state. Calling `New` again creates an independent generator object,
not a guarantee of statistically independent streams. Nutria preserves
the sequence for the same seed and draw calls across releases and
between native and WebAssembly. The initial algorithm is SplitMix64
with unsigned 64-bit wraparound from the seed's bit pattern. Draw
64-bit words until one is at least `2^64 mod n`, then return its
remainder modulo `n`. Even `IntN(rng, 1)` consumes one word and returns
zero. Each attempted draw counts against the execution budget.

For a fresh seed in a normal run, explicitly call `random.SystemSeed()`
and pass the returned `Int` to `New`. It reads eight bytes from the
host's secure entropy source. Save the resulting exact integer to replay
the draws. `SystemSeed()` fails with `N3008` during tests, including
calls through helpers and process fixtures. The generator is for
simulations, games, and sampling, **not for secrets or tokens**.
See the [streaming log sampler](../../examples/log_sampling) for a
reproducible 1-in-5 sample.

## Collections and iteration

Lists are ordered; indices start at zero. Negative and out-of-bounds indices
are errors. With `import collections/list`, `list.Append(xs, item)` adds
one item in place and returns null. List bindings and arguments share the
same object. Changing the length of a list while it is being iterated is an error,
including through an alias. `list.Slice(xs, start, end)` makes an
independent, shallow copy using integer bounds
`0 <= start <= end <= Len(xs)`. The end is excluded; equal bounds
yield an empty list. Nested objects stay shared. Copying entries counts
against the execution budget.

`xs[i] = value` replaces an existing slot in place. An index equal to the
length fails instead of appending. The slot must exist both before the
right-hand side runs and when the new value is stored. Aliases see replacements. Replacing a slot
during iteration is allowed: the loop sees the updated value if it has not
yet visited that slot. Replacing a slot of the input list during
`list.Sorted` is an error.

`list.Pop(xs)` removes and returns the last item in place. It takes one
list, does not shift or copy the remaining items, and stops at the call
site if the list is empty. `list.TryPop(xs)` does the same removal and
returns a Result: `ok(item)` on success (including `ok(null)`) or
`err("empty_list", message)` if empty. Incorrect arguments, attempts to
pop the list being iterated or sorted, and execution-budget violations
remain fatal for both APIs. Aliases see the removal. A condition loop
such as `for Len(stack) > 0 { ... }` can pop from and append to its worklist.
See the [depth-first stack example](../../examples/list_stack).

`list.Reverse(xs)` returns a new shallow copy in reverse order without
changing `xs`. For example, `list.Reverse([1, 2, 3])` yields `[3, 2, 1]`.
Appending to either list does not change the other list, but any nested
objects are still shared. Reversing a list takes time and space
proportional to its length and counts each copied entry against the
execution budget.

`list.Sorted(xs, ComesBefore)` returns a stable shallow copy. The named
Nutria callback takes two values and must return a boolean: true only
when the first value should precede the second. Equal items (neither
comes before the other) keep their input order. The runtime checks the
callback's arity and each returned value, but assumes a consistent ordering.
Do not change the values being compared or depend on callback order or count.
Appending to or popping from the input list during the sort is an error,
including through aliases. Other callback effects are not rolled back. Copying entries,
comparisons, and callback execution count against the execution budget.

Strings index by Unicode code point. `for ch := s` yields each code point as
a one-code-point string; `for i, ch := s` also yields its zero-based code-point
index, so `ch == s[i]`. Iteration is left to right, evaluates the input once,
and does not normalize the text or combine visible characters. For example,
`"éa"` yields `(0, "é")` and `(1, "a")`; a separate combining accent is its
own iteration. An empty string yields nothing.

Dictionaries iterate in insertion order. A missing key or duplicate literal key is an error.
Sets keep first-insertion order and collapse duplicate members. Dictionary
keys and set members are integers, strings, or booleans. The empty braces
literal is an empty dictionary. Indexed assignment updates an existing list
slot or a dictionary entry. For dictionaries, `d[k] = v` evaluates the
receiver, key, and value once, in
that order, then updates the dictionary. A new key is appended; replacing a
value does not move the key. Assignments and function calls share dictionary
objects, not copies. During a loop over a dictionary, existing values may be
updated but inserting a new key into the same dictionary is an error, even
through an alias. A key/value loop reads the value when it visits each key.
List iteration yields a value or index/value; dictionary iteration yields
a key or key/value; set iteration yields a member.

`import collections/dict` supplies `dict.Get(d, k, fallback)`. It returns
the fallback only if the key is absent, not if its value is null, false, or
zero. Like any ordinary call, its arguments are evaluated before the call.
A missing indexed read remains an error.

With `import collections/set`, `set.New()` creates an independent empty set.
`set.Add(s, member)` inserts in place and returns true for a new member or
false if it was already present. A duplicate keeps its original position.
`set.Contains(s, member)` reports membership without changing the set.
Keys of different types are distinct (for example, `1`, `"1"`, and `true`).
Assignments and function calls share the same set. Any `Add` during
iteration over that set is an error, even for a duplicate or through an
alias; `Contains` remains allowed. `New`, `Add`, and `Contains` each charge
one builtin step.

`set.FromList(xs)` creates an independent set from a list without changing
the list. It walks the list once, keeps first-seen order, and grows the set
only for distinct members. It charges one step per input item up front,
including duplicates. An unsupported member stops at the call site and
reports its zero-based index; no partially built set is returned.
See the [path deduplication example](../../examples/set_dedup).

Use `0..<Len(xs)` for an ascending half-open index range. It is empty
when the list is empty, and does not reverse if the start exceeds the end.
The bounds must be integers and there is no explicit step for `..<`.
When you already have a collection, prefer iterating over it directly.

Ranges written with `..` are inclusive when the step lands on the endpoint. For example,
1..3 yields 1, 2, 3; 3..1 yields 3, 2, 1; and 1..6..2 yields 1, 3, 5.
An explicit step must be nonzero and point toward the endpoint. Ranges
are evaluated as integer sequences without allocating a whole list.

## Data and diagnostics

Print concatenates arguments without adding a newline; Println separates
arguments with spaces and ends with a newline. Len takes a string, list,
dictionary, or set. enc/json provides Load (relative file path), Loads
(string), and Dumps (deterministic JSON with sorted object keys). JSON
objects use string keys, reject duplicates, and preserve input member
order for iteration. On the native CLI, `json.Load` follows the same exact-file
[grants](#read-granted-files-in-native-scripts) as text reads. Go hosts supply
a restricted filesystem instead.
JSON input must be valid UTF-8. Invalid UTF-8 in whole-document JSON input
(including HTTPS responses) is rejected as `invalid_json`; streamed input
reports `invalid_utf8` instead. In all these modes, a `\ud800`-`\udfff` escape
is accepted only as part of a surrogate pair such as `"\ud83e\udda6"` (🦦).
Unpaired surrogate escapes are rejected as `invalid_json` rather than silently
replaced with U+FFFD. Streamed validation covers consumed input, including fields
that the stream skips.
JSON output rejects cyclic collections; sharing a nested object without
a cycle remains valid.

`json.Load` and `json.Loads` stop the run on failure. To recover from
expected file input errors, use `json.TryLoad(path)` with
`import core/result`. It returns a dedicated result, not a dictionary or
a JSON value. `result.Ok(r)` checks success; `result.Value(r)` returns
the decoded value, including null. On failure, `result.Code(r)` returns
`not_found` for missing files, `io_error` for unreadable or non-regular
files, or `invalid_json` for rejected JSON contents; `result.Error(r)`
gives a readable message. Only the codes are stable. Reading the wrong
side is a runtime error.

Wrong arguments, unsafe paths (including unverifiable symbolic links),
and file-size, JSON depth, or execution limits still stop the run.
This is opt-in file input recovery, not general exception handling.

The `ok`/`err` form of `match` evaluates its Result once and runs exactly
one arm:

```nutria
match json.TryLoad(path) {
  ok(value) { Println(value) }
  err(code, message) { Println(path, code, message) }
}
```

Exactly one `ok(value)` and one `err(code, message)` are required, in
either order. An arm may be empty, and `_` discards a binding. Arm bindings
are reassignable, scoped to that arm, and may not shadow visible locals.
An `ok` arm also handles a successful null value. A non-result operand
is a runtime error; fatal diagnostics from evaluating the operand propagate
without entering either arm. Control flow inside an arm works as in an
`if` block. `match` is a reserved keyword; `ok` and `err` are arm
labels only in that context. Other statement forms support value, enum,
and restricted tuple cases; see the [language spec](spec.md). There is no
match expression. The `result.*` helpers remain supported.

Scripts can construct Results using `result.Success(value)` and
`result.Failure(code, message)`. Success takes exactly one storable value,
including null, and retains the value without copying. Explicitly nested
Results are handled independently by separate matches. Failure takes two
Strings; the code must be 1–64 ASCII characters matching
`[a-z][a-z0-9]*(?:_[a-z0-9]+)*`. The message is retained unchanged.
An invalid code is fatal (N3039), including a provably invalid literal
under `nutria check`; wrong argument counts and kinds remain fatal.
Script-created codes may match native codes but do not imply trusted
origin, capabilities, or evidence. These constructors do not catch
diagnostics or implicitly propagate failures.

A bare expression statement cannot silently discard a Result: either
variant stops with N3029 at the statement. Use `match` to handle both
outcomes, or write `let _ = call()` (or `_ = call()`) to discard either
intentionally. The call runs before this runtime check; its effects
are not undone.

With `import io/text`, `text.Load(path)` reads a regular UTF-8 file
(relative to the program root, maximum 1 MiB) and returns a string.
It uses the same path and symlink checks as JSON input, and stops on
failure. `text.Words(s)` returns a case-preserving list of Unicode
letter runs: combining marks can extend a run but cannot start one.
Digits and punctuation split runs. `text.Lower(s)` applies simple
Unicode lowercasing; it does not normalize or perform full case folding.
Tokenization and lowercasing charge the existing execution budget.
The text API does not implement locale-specific word segmentation.

`text.ByteLen(s)` returns the number of UTF-8 bytes already stored in a String,
in constant time and without encoding, copying, normalizing, or scanning it.
`Len(s)` still counts Unicode scalars, as do indexing and iteration. For example,
`Len("é")` is 1 while `text.ByteLen("é")` is 2; `Len("e\u0301")` is 2 while
`text.ByteLen("e\u0301")` is 3. An emoji such as `"🙂"` has 1 scalar and
4 bytes. NUL has one byte. No capability is required; wrong argument count
or a non-String argument is fatal, as is an input above the existing
`io/text` 1 MiB limit. The ordinary expression/call budget applies, with no
length-dependent work in the helper.

`text.CodePoint(ch)` returns the Unicode scalar value of a String containing
exactly one code point. `text.FromCodePoint(n)` returns the single-code-point
String for an Int from U+0000 through U+10FFFF, excluding the surrogate range
U+D800–U+DFFF. NUL, U+FFFD, unassigned scalars, and noncharacters are accepted.
Neither operation normalizes text: `"\u00e9"` is one code point,
while `"e\u0301"` is two.

The strict forms fail on invalid data, and `nutria check` also rejects invalid
literals passed directly to them. Use `text.TryCodePoint` to recover from
`invalid_code_point_count` and `text.TryFromCodePoint` to recover from
`invalid_code_point`. Wrong arity and wrong argument types remain fatal for
all four functions. None requires a capability grant.

Use `text.Lines(path)` to read one line at a time without loading the
whole file:

```nutria
let lineCount = 0
for line := text.Lines("notes.txt") {
  lineCount = lineCount + 1
}
Println(lineCount)
```

`text.Lines` creates a description, not an open file. Each `for` takes
one binding and opens the file from the beginning, using the same path
and regular-file rules as `text.Load`. The loop closes the file at EOF
or on `break`, `return`, or error. Blank lines and a final unterminated
line are yielded; LF and CRLF endings are removed. Other bytes, including
a lone CR, are preserved if the line is valid UTF-8.

Each line may contain up to 64 KiB excluding its ending. Each traversal
may consume up to 8 MiB including line endings. The limits apply to
what the loop consumes, so an early `break` need not inspect the rest
of the file. A read failure, invalid UTF-8, or exceeded limit stops the
program; it never acts like EOF. Each iteration and its body use the
existing execution budget. Streaming a file does not make every operation
on that file fit within the budget.

`text.WordCounts(text.Lines(path))` counts all words in one pass and
returns a dictionary in first-seen order. It uses the same Unicode word
rules as `text.Words`, with no temporary list of words. Case is preserved
by default (`"exact"`); pass `"lower"` as the second argument for the
same simple lowercase conversion as `text.Lower`. It stops at the
existing stream limits or if a 65,537th distinct word is encountered.
The native count charges one step per line, one per started 32-byte
block of line content, and one per word tallied. These charges share
the existing 1,000,000-step program budget; dense inputs can still
exhaust it.

Errors carry a source file, line, and column and produce a nonzero CLI
exit status. The prototype bounds source size, runtime expression and call
depth, operations, input, and output. Runtime errors and write failures
can leave already-emitted output on stdout; scripts are not transactions.

## HTTPS JSON

Import `net/http` and use `http.TryGetJSON(url)`. Native CLI scripts need
`--allow-net`; embedded runs need exact host names in `HTTPSHosts`. The
Playground has no live HTTPS. See [HTTPS JSON](network.md) for constraints,
Result codes, and offline fixtures.

## Create new text files

On Linux and macOS the native CLI can grant creation of one exact new file:

```sh
nutria --allow-create=out.json report.nutria
```

```nutria
pkg main
import (io/text, core/result)
fun Main() {
    let r = text.TryCreate("out.json", "{}")
    Println(result.Ok(r))
}
```

`text.TryCreate(path, contents)` takes an exact script-relative slash path and up to
1 MiB of valid UTF-8 text. The parent must already exist; no directory listing,
parent creation, overwrite, append, or read authority is implied. Repeat the flag
for distinct paths or use `fs.create` in a version-1 policy file. A missing grant
is fatal (`N3036`) with a grant hint; invalid paths and symlink components are
fatal without a grant hint. Existing non-link targets return `already_exists`,
missing parents return `not_found`, and ordinary I/O failures return `io_error`.

The runtime stages the complete file privately in the destination directory,
then publishes it atomically without replacing an existing name. The file has
owner-only permissions (possibly further restricted by umask). No partial file
is published at the target on failure; temporary staging entries are cleaned up
on ordinary returns. This is not a transaction across calls or a crash-durability
guarantee. A later script failure does not roll back a successful create. Runners
must control the script directory and its ancestors; this is not a sandbox for
hostile processes that can concurrently modify the runner's filesystem.

A run can make at most 128 create attempts, including ordinary recoverable
failures. Each granted attempt charges one step plus one per started 16 bytes of
content, before performing I/O (in addition to normal call evaluation).
Go embedding retains its trusted `CreateFS` adapter requirement, including its
own containment, no-overwrite and storage guarantees. The Playground, WASI,
REPL and test fixtures cannot receive native create grants.

## Local closures

See [local closures](closures.md) for anonymous `fun` expressions and their
read-only scalar captures.

## Unreachable statements

Nutria rejects the first unreachable statement in a block with `N2004` before
running the program. This applies after `return`, `break` or `continue`, and after
an exhaustive `if` or `match` whose branches all leave the current block. A
return inside only one branch does not make the code after the branch
unreachable. The checker does not predict loop iterations or calls, and a
return inside a closure does not leave the function that created it.

## Integer bitwise operators

Nutria’s signed 64-bit `Int` supports bitwise AND (`&`), XOR (`^`), OR
(`|`), complement (`~`), left shift (`<<`) and sign-preserving right
shift (`>>`). Operands must be `Int`; there are no implicit conversions.
Shift counts must be in `0..63`. Left shift must fit in `Int`, so
`1 << 63` fails but `-1 << 63` produces the smallest `Int`. Invalid
operands, counts and left-shift overflow report `N3006` at the operator.

From tighter to looser: unary operators, multiplication/division/remainder,
addition/subtraction, shifts, `&`, `^`, `|`, range, comparisons, and
logical operators. For example, `row & col == col` compares the result
of `row & col`, and `1 << n + 1` means `1 << (n + 1)`.

`&=`, `^=`, `|=`, `<<=`, and `>>=` update existing variables or
dictionary keys under the same evaluation and no-write-on-error rules
as arithmetic compound assignment.

## Repeating text

`text.Repeat(s, count)` from `io/text` repeats a `String` an `Int` number
of times. Zero gives an empty string. Negative counts and results larger
than 1 MiB are rejected before allocation with `N3007`. The limit is in
UTF-8 bytes. See the [Sierpiński triangle example](../../examples/fractal).

With `import io/text`, `text.Split(s, sep)` requires two strings and a
nonempty literal separator. It splits from left to right at every
non-overlapping match and returns a new list. It preserves empty fields:
`text.Split("a||b|", "|")` returns `["a", "", "b", ""]`.
If the separator is absent, the result contains the original string; an
empty input returns `[""]`. It does not trim fields or interpret escapes,
regular expressions, or CSV quotes.

Each argument is limited to 1 MiB and the result to 16,384 fields. Wrong
arguments, an empty separator, or a size limit produce `N3010` at the
call site. No partial list is returned. See the
[delimited log example](../../examples/text_split).

`text.TrimSpace(s)` removes Unicode whitespace from both ends of a string
and leaves whitespace inside the string unchanged. It does not remove
punctuation or zero-width space. Empty and all-whitespace strings return
`""`. Invalid arguments or inputs larger than 1 MiB fail with `N3011`.

`text.Join(parts, sep)` requires a list containing only strings and places
the string separator between items. Empty fields stay in place, an empty
separator concatenates the items, and an empty list returns `""`.
For example, `text.Join(["a", "", "b", ""], "|")` returns `"a||b|"`.
It does not convert numbers or other values to strings. An invalid item
is reported by its zero-based index; invalid arguments or output over
1 MiB fail at the call site with `N3012` before allocating the result.
See the [log cleanup example](../../examples/log_cleanup).

### Raw multiline strings

Start a raw String with three double quotes followed by a physical line
break. The closing triple quote begins a line after optional spaces or tabs.
Characters such as `)` or `,` can follow the closing delimiter as ordinary
source. For example:

```nutria
pkg main
import io/text

fun Main() {
    let prompt = """
    Summarize findings for engineers.

    Return JSON: {"summary": "..."}
    """
    Println(prompt)
    Println(text.Format("""
    # Scan summary

    Findings: {}
    """, 12))
}
```

The closing delimiter's exact spaces and tabs are removed from each content
line. A nonblank line without that prefix is an error. Blank lines without
the full prefix contribute an empty line; extra spaces or tabs after a
matched prefix are retained. The line breaks adjacent to the delimiters are
not included. Add an empty content line to include an initial or final
newline. As elsewhere in source, CRLF and CR line endings become LF.

Backslashes and braces are ordinary characters. There is no interpolation,
escape processing, or backslash continuation. A triple quote inside a line
is content unless it is the first non-indentation text on that line.
Editor soft wrap does not insert line breaks. Use `text.Join` with an explicit
separator if the source should wrap without adding a newline. If you pass
the String to `text.Format`, double braces in the template when you want
literal braces in the formatted result.

The formatter preserves the literal body and its closing margin. Malformed
multiline delimiters or indentation produce `N1002`. Multiline literals work
in source files and in the interactive terminal REPL. Piped REPL input
is evaluated line by line and does not accept them. See the
[runnable prompt example](../../examples/multiline_prompt).

### Formatting values as text

`text.Format(template, values...)` returns a String without printing. Each
`{}` uses the next argument, in order. Strings are inserted as-is; Int,
Float, Bool, and `null` use their ordinary printed form. Lists and dictionaries
are not formatted implicitly. Use `text.Join` or `json.Dumps` explicitly.

`{:.Nf}` takes a Float and displays exactly N decimal places (0 through 16,
written with one or two ASCII digits). It rounds the stored binary64 value
to nearest, with exact ties to even, and preserves the sign of zero. It does
not change the numeric value or convert Int to Float.

```nutria
pkg main
import io/text

fun Main() {
    let report = text.Format("Findings: {}\nTop score: {:.1f}", 12, 9.84)
    Println(report)
}
```

Double braces `{{` and `}}` produce one literal brace. Argument strings aren't
interpreted as templates. Format preserves all other template whitespace,
including line endings, and adds no final newline. A template can be a
literal or a String loaded with `text.Load`.

Wrong argument counts and invalid placeholders in literal templates are
reported before the script runs, including by `nutria check`. Dynamic
templates and argument types are checked at the call site. Format errors
use `N3018`, and positions in error messages refer to one-based bytes in the
decoded template. The template and result are each limited to 1 MiB; failures
never return a partial String.

### Replacing several literals

Use `text.NewReplacer(rules)` to prepare an ordered list of
`[search, replacement]` String pairs, then reuse it with
`text.Replace(replacer, s)`. The replacer is immutable: changing the
original list does not change its rules.

```nutria
pkg main
import io/text

fun Main() {
    let escape = text.NewReplacer([["&", "&amp;"], ["<", "&lt;"], [";", "&#59;"]])
    Println(text.Replace(escape, "a < b;")) // a &lt; b&#59;
}
```

Matches are literal and case-sensitive, with no Unicode normalization.
The scan uses only the original input, left to right, and never matches
overlapping spans. When two rules can match at the same position, the
first listed rule wins. An empty replacement deletes its match; an empty
rule list leaves the input unchanged.

An empty or duplicate search String gives `N3017` at the
`text.NewReplacer` call site. For rules supplied by external input,
`text.TryNewReplacer(rules)` returns `ok(replacer)` or
`err("invalid_rule", message)` for those two cases. Diagnostics use
zero-based rule positions. Wrong argument types or malformed pairs, more
than 64 rules, and more than 1 MiB of combined rule text still stop at the
call site with `N3017`. Replacement input and output are each capped at
1 MiB, and all limits count bytes. Step-budget failures remain fatal.
A failed replacement never returns a partial string.

### Checking text

`text.HasPrefix(s, prefix)` checks the beginning of a string,
`text.HasSuffix(s, suffix)` checks its end, and
`text.Contains(s, part)` checks anywhere. All take two strings and return
a boolean. Comparisons are literal and case-sensitive; they do not
interpret regex syntax or normalize Unicode. An empty pattern always
matches, even for an empty input. Wrong arguments or strings over 1 MiB
fail at the call site with `N3014`.

```nutria
pkg main
import io/text

fun Main() {
    Println(text.HasPrefix("WARN|timeout", "WARN|")) // true
    Println(text.HasSuffix("report.json", ".json")) // true
    Println(text.Contains("request timed out", "timed out")) // true
}
```

Use `text.HasAnySuffix(s, [".json", ".yaml"])` to check several literal,
case-sensitive suffixes in one call. An empty list returns false; an empty
suffix matches any string. The list may contain up to 64 strings. The input and
each suffix may be at most 1 MiB. All suffixes are validated, even after a match.

Use `text.IsBlank(s)` to test for an empty string or one made entirely of Unicode
whitespace. It uses the same whitespace rule as `text.TrimSpace(s) == ""`, but
stops at the first non-whitespace character. Its input may be at most 1 MiB.


### Recoverable text reads

`text.TryLoad(path)` reads a bounded UTF-8 file and returns a Result.
`text.TryLines(path)` returns a lazy file stream for a one-binding `for`
loop. Each traversal opens its own file and yields `ok(line)` for every
valid line. Clean EOF ends the loop without an extra item. A recoverable
failure yields one `err(code, message)` and ends that traversal. Earlier
lines and any effects from processing them are not rolled back. A
`break` closes the file without reading the rest.

Both APIs use `not_found` for a missing file, `io_error` for ordinary
I/O failures, and `invalid_utf8` for invalid text. Wrong argument
types, path confinement, and resource limits remain fatal. The existing
size limits still apply. `text.Lines` and `text.Load` remain fail-fast;
`text.WordCounts` only accepts the plain-string stream.

```nutria
pkg main
import io/text

fun Main() {
    for item := text.TryLines("allowlist.txt") {
        match item {
            ok(line) { Println(line) }
            err(code, message) { Println(code, message) }
        }
    }
}
```

### Standard input

`text.ReadLine()` reads one line from stdin and returns a string without
its LF or CRLF ending. A blank line returns `""`; EOF before any data
for that read stops at the call site with `N3013`. A final line without
a newline is valid. The function takes no arguments and writes nothing.
Use `Print` separately for a prompt:

```nutria
pkg main
import io/text

fun Main() {
    Print("Enter your age: ")
    let age = text.ReadLine()
    Println(age)
}
```

In a native CLI script, `text.StdinLines()` is a forward-only text line
stream. It reads on iteration, not when the handle is created. Sequential
loops and `text.ReadLine()` calls share one buffered reader:
`break` or `return` leaves the remaining lines for the next loop, and after EOF
a new loop runs zero times. For example, read a header with `ReadLine()`
and then iterate over the remaining records. Starting a nested stdin
reader, including calling `ReadLine()` from an active stdin loop, fails
with `N3013`. Use one loop binding; `text.WordCounts(text.StdinLines())` can
also consume the remainder. The interpreter does not close stdin.

Input uses the same UTF-8, LF/CRLF, and 64 KiB line rules as `text.Lines`.
The 8 MiB traversal limit counts all stdin bytes consumed across individual
reads and loops. Read failures, bad UTF-8, and exceeded limits stop the run. Tests, the REPL, and WebAssembly do not read host stdin.

```sh
cat examples/log_sampling/sample.txt | nutria examples/log_sampling/main.nutria - 42
```

In this example, the script explicitly treats a `-` argument as stdin.
`text.Lines("-")` itself still means a file named `-`.

## Regular expressions

Import `regex` to search text with Go's RE2-style engine. Lookaround and
backreferences are not supported. Patterns use ordinary Nutria strings;
prefer `[0-9]` for ASCII digits, or write `"\\d"` to use the shorthand.

- `regex.Compile(pattern)` creates an opaque, reusable pattern. An
  invalid pattern stops at the call site. `nutria check` and the editor
  flag invalid string literals passed directly to this function without
  executing the program.
- `regex.TryCompile(pattern)` returns a Result with code
  `invalid_pattern` for malformed or unsupported patterns. Use it for
  patterns supplied at runtime. Argument errors and Nutria resource
  limits are fatal.
- `regex.Match(compiled, text)` checks for a match anywhere. Use explicit
  anchors for whole-string validation.
- `regex.FindFirst(compiled, text)` returns `found`, `text` (the complete
  match), and `groups` in capture order, excluding the complete match.
  Each group has `name` (empty for unnamed groups), `matched`, and
  `text`. No match gives false, empty text, and an empty list. An empty
  match still gives true. An absent optional group has `matched: false`
  and empty text.

Compile once before a loop and reuse the result. Patterns are limited
to 4096 bytes and 64 captures, with an additional complexity limit.
Search input and the total returned text (including the full match)
are each limited to 1 MiB. Compilation and searching also count against
the execution budget. This API works in native and WebAssembly builds.
See [the log example](../../examples/regex_log/main.nutria).


### Streaming JSON from stdin

In a native script, `json.TryStdinItems("runs[].results[]")` (from `enc/json`)
yields one `Result` per finding, in input order. `[]` alone selects a top-level
array's elements. Use dots between literal object field names and `[]` to
descend through array elements. A missing field or empty array yields no items;
a value of the wrong container type ends iteration with `invalid_json_shape`.
There are no filters, indexes, recursive descent, or escapes for dots or brackets
in keys. Paths are limited to 256 bytes and 32 field/array steps.

Handle the stream in a one-binding `for` loop with `match`, just like
`text.TryLines`. Bad JSON or bad UTF-8 yields a terminal error result, and clean
end of input yields no extra item. If you stop the loop early, the unread tail
is not validated. A completed traversal checks for trailing content. Accumulating
a summary and emitting it only after traversal avoids publishing a partial
summary on malformed input.

The reader owns stdin for one traversal; do not mix it with text stdin readers
or start a second JSON stdin loop. It is unavailable in tests, the REPL, and
the Playground. The input is capped at 8 MiB, selected values at 1 MiB of input
bytes, and JSON nesting and execution still have limits. Exceeding a limit is
fatal. The ordinary text line and JSON loading limits are unchanged.
