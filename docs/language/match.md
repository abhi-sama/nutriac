# Match statements

An ordinary match evaluates its subject once, then runs the first matching arm:

```nutria
match value {
    case 0 { Println("integer zero") }
    case Int(n) { Println(n) }
    case Float { Println("float") }
    case false { Println("false") }
    else { Println("something else") }
}
```

Literal cases support integers, floats, strings, Booleans, and `null`. Numeric
literals can include a sign. A literal uses the same equality as `==`:
`0`, `0.0`, and `false` are different; `-0.0` and `0.0` are equal.

Type cases check only the outer type: `Int`, `Float`, `Bool`, `String`,
`List`, `Dict`, `Set`, or `Tuple`. For example, `List` also matches a list with mixed
element types. An optional name, as in `Int(n)`, is reassignable and visible
only in that arm, with the usual no-shadowing rule. The word `case` remains
available as an identifier elsewhere.

A type case can add an explicit Boolean guard. Nutria checks the type
first, then evaluates the guard with the optional binding in scope. If
the guard is false, matching continues with the next arm. A non-Boolean
guard is an error, just like a non-Boolean `if` condition.

```nutria
match age {
    case Int(n) if n < 2 { Println("infant") }
    case Int(n) if n < 18 { Println("minor") }
    case Int { Println("adult") }
    else { Println("not an integer age") }
}
```

An earlier guarded case does not make later cases of that type unreachable.
An earlier unguarded case of that type still does. Literal, `else`, and
Result arms do not accept guards. For conditions that do not select on a
common value, use `if` / `elseif`.

Put narrower cases first. Nutria reports a provably unreachable case before
execution, for example `case 0` after `case Int`. A final `else` is required
unless an explicit enum contract proves the match is exhaustive.
There is no fallthrough. A match does not produce a value: `return` inside an arm
still returns from the enclosing function, and `break` or `continue` still
applies to the enclosing loop.

## Enum cases

```nutria
enum Event { Start, Retry }

fun Describe(event: Event) String {
    match event {
        case Event.Start { return "start" }
        case Event.Retry { return "retry" }
    }
}
```

Use the qualified variant name. `case Event.Start` matches that exact value,
not another enum's `Start` or the string `"start"`. An incompatible arm
on a known enum is diagnosed before execution. On an untyped subject, a
mismatch simply continues to the next arm or `else`.

Here `event: Event` supplies the explicit contract, and both variants
are covered. Adding another variant requires a new case or an explicit
`else`. An untyped local such as `let event = Event.Start` still needs
`else`.

## Tuple cases

```nutria
match (phase, event) {
    case (Phase.Running, Event.Fail) if attempt < 3 { return (Phase.Waiting, true) }
    case (Phase.Running, Event.Fail) { return (Phase.Failed, true) }
    else { return (phase, false) }
}
```

A tuple pattern matches exactly its number of slots. Use scalar literals,
qualified enum variants, or `_` to ignore one slot. Lists, tuples of other
lengths, and wrong enum variants skip the arm. For an inline tuple subject,
if an explicit parameter or read-only field contract proves a slot's enum
type, a variant of a different enum in that slot is diagnosed before
execution. Guards run only after the
pattern matches; a false guard continues to the next arm. Named bindings,
nested patterns, and rest patterns aren't supported. Always include a final
`else`. Put more specific cases before unguarded cases that cover them.

[Runnable state-machine example](../../examples/enum_state_machine/main.nutria)

A Result match uses the same keyword but still requires both `ok(value)` and
`err(code, message)`; it cannot mix those arms with `case` or `else`. Use that
form for Results rather than passing them to an ordinary match.

[Runnable example and tests](../../examples/value_match/main.nutria)
