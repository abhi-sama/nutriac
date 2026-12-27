# Look up the standard library

`nutria doc` describes the packages, functions and types of the installed version:

```sh
nutria doc                    # every package, and a short example program
nutria doc io/text            # every export of one package
nutria doc text.Split         # one function
nutria doc Println            # a function that needs no import
```

A package can be named by its import path or by its default alias, so `io/text.Split` also works.
The command covers standard packages only, not packages in a local program.

```text
$ nutria doc text.TryLoad
import io/text
// Read, search, split and format text.

text.TryLoad(path: String) Result
    Read a whole file, or return err not_found, io_error or invalid_utf8.
    Effects: fs.read
    Needs: --allow-read=PATH
```

Signatures use the syntax of a function declaration.
A parameter without a type accepts several types or a value that no contract can name, such as a compiled pattern.
A missing result type means the function returns such a value, a stream, or nothing useful.
`values...` accepts any number of arguments, and `mode = "exact"` can be left out.

`Needs` is the option that a native script run must grant.
See [host access by runtime](runtime.md#host-access-by-runtime) for the rules, and [effects](effects.md#categories) for the effect names.

## JSON for tools

`--format=json` prints one object on one line:

```sh
nutria doc --format=json text.TryLoad
```

```json
{
  "schema_version": 1,
  "packages": [
    {
      "path": "io/text",
      "name": "text",
      "summary": "Read, search, split and format text.",
      "exports": [
        {
          "name": "TryLoad",
          "kind": "function",
          "signature": "text.TryLoad(path: String) Result",
          "summary": "Read a whole file, or return err not_found, io_error or invalid_utf8.",
          "effects": ["fs.read"],
          "grant": "--allow-read=PATH",
          "cli": true,
          "arguments": {
            "min_args": 1,
            "max_args": 1,
            "alternatives": [[["String"]]]
          }
        }
      ]
    }
  ]
}
```

Every query returns this shape.
The overview has no `exports`, and adds an `example` field with the source of a complete program.
`kind` is `function` or `type`.
`name` in a package is its default alias, and is empty for `builtin`, which is not imported.
`grant` is left out if a script run needs none.
`cli` is false if only a Go host can grant what the function needs, as for `text.TryCreate`.
Functions include additive `arguments` metadata. `min_args` and `max_args` are
inclusive; `max_args: -1` means variadic. Each alternative lists accepted
outer kinds per argument position (the final position repeats for variadic
calls). A null position means no statically enforced kind rule. Correlated
alternatives distinguish, for example, two Ints or two Floats in
`math.Min` from arbitrary mixed numeric arguments. Types have no argument
metadata. These rules are conservative, not a promise that a call will
succeed: runtime validation still checks values, grants and other conditions.
A consumer should reject an unknown schema version.

An unknown name prints a [diagnostic](diagnostics.md) to stderr and exits with status 1:

```text
$ nutria doc text.Spilt
error[N2001]: package io/text does not export "Spilt"
hint: Did you mean "Split"?
```

An unknown export is N2001 and an unknown package is N2012.
With `--format=json` the diagnostic is JSON too.
Invalid options and an empty name exit with status 2.
