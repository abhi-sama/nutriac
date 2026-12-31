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
The overview has no `exports`, and adds an `example` field with the source of a complete program. Individual exports may also have an additive `example` field containing a tested usage snippet; absence means no snippet has been curated yet. The shared language server uses the installed catalog for native completion descriptions, hover, and parameter hints.
`kind` is `function` or `type`.
`name` in a package is its default alias, and is empty for `builtin`, which is not imported.
`grant` is left out if a script run needs none.
`cli` describes the native Linux/macOS CLI, not browser/WASI availability or actual authority. `text.TryCreate` needs an exact native create grant or trusted Go adapter.
Functions include additive `arguments` metadata. `min_args` and `max_args` are
inclusive; `max_args: -1` means variadic. Each alternative lists accepted
outer kinds per argument position (the final position repeats for variadic
calls). A null position means no statically enforced kind rule. Correlated
alternatives distinguish, for example, two Ints or two Floats in
`math.Min` from arbitrary mixed numeric arguments. Types have no argument
metadata. These rules are conservative, not a promise that a call will
succeed: runtime validation still checks values, grants and other conditions.
A consumer should reject an unknown schema version and tolerate additive fields
within a supported version. Consumers that reject every unknown key need updating.

### Experimental descriptor pilot

The optional `contract` object is available for the seven audited exports
`text.TryLoad`, `math.Min`, `text.Split`, `list.Map`, `json.TryQuery`, `text.ByteLen`, and `text.TryCreate`
when the export is installed. JSONPath requires its experimental tag; Map is
absent from isolated typed-loop builds unless parallel support is enabled.
For installed exports, an absent contract means not yet enriched, not a
guarantee of no effects or failures. This does not change Nutria syntax or type checking.

For `math.Min`, the two ordered `returns` shapes correspond to the two
ordered argument alternatives: Int, then Float. A single return shape applies
to all alternatives. Shapes can carry a List's `element` or Result's `success`
shape; an `unknown` shape includes a reason. These are documentation
guarantees about successful returns, not general inference.

`failures.recoverable_codes` describes error-valued Results returned directly
by the native export (not a Result inside a list, for example).
`recoverable_complete` distinguishes an audited empty set from an incomplete
enumeration. `fatal_categories` and `fatal_codes` are known examples, not an
exhaustive fatal list: cancellation, resource exhaustion, argument errors
and capability denials remain fatal where applicable. See [diagnostics](diagnostics.md).

`capabilities.requirements` names required capability categories, resources
and zero-based argument positions where known. `complete: false` means
requirements cannot be exhaustively established by this descriptor (e.g. a
callback). A known empty list is different. Metadata does not evaluate grants,
show active credentials/permissions, or authorize anything. Runtime checks
remain authoritative.

`availability.installed` is true only for an export actually present in the
current build's registry. Platform classes and build condition describe where
the export can exist, not authority or guarantee of successful execution.
The separate [all-build source catalog](../generated/native-api-catalog.json)
has no installed claim and is explicitly marked incomplete during the pilot;
it includes build-gated names. Its argument rule diagnostic fields are null
when no dedicated diagnostic is supplied. Do not use it instead of checking
the installed binary.

Regenerate with `go generate ./compiler`; verify with
`(cd compiler && go run ../internal/cmd/gennativedocs -check)`. Edit
`compiler/native_docs.json` rather than the generated Go files. Runtime
registrations remain the availability authority and effect inspection remains
the effect authority during this prototype.



An unknown name prints a [diagnostic](diagnostics.md) to stderr and exits with status 1:

```text
$ nutria doc text.Spilt
error[N2001]: package io/text does not export "Spilt"
hint: Did you mean "Split"?
```

An unknown export is N2001 and an unknown package is N2012.
With `--format=json` the diagnostic is JSON too.
Invalid options and an empty name exit with status 2.
