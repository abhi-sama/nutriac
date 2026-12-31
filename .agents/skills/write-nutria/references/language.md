# Nutria patterns for code generation

## Syntax that is easy to mistranslate

| Intent | Nutria form | Constraint |
| --- | --- | --- |
| Define a function | `fun twice(n: Int) Int { return n * 2 }` | Return type follows the closing parenthesis. An upper-case initial exports a package function. |
| Declare or reassign | `let n = 0`, then `n += 1` | No global variables. Visible locals and import aliases cannot be shadowed. |
| Walk a collection | `for value := xs`, `for i, value := xs` | One binding on a Dict yields keys. Use two for key and value. A range, Set or stream takes one. |
| Repeat while true | `for n > 0 { n -= 1 }` | Use Bool conditions and `elseif`. No implicit truthiness. |
| Visit valid indices | `for i := 0..<Len(xs)` | Half-open bounds handle empty inputs. Inclusive `..` can count downward. |
| Handle a single match action | `case Kind.Small -> return 1` | Match is a statement. Use a brace arm without an arrow for declarations, nested control flow or several statements. |
| Update a record | `let next = Order { ...old, paid: true }` | Name the same record type. Put one base first. Nested mutable values remain shared. |
| Declare a method | `fun Order::IsPaid(self) Bool { return self.paid }` | Call as `order.IsPaid()`. Fields are read-only. |
| Unpack a tuple | `let (next, _) = gate.Step(signal)` | Use `_` to discard. A `Tuple` contract checks the outer kind. |
| Convert numeric text | `strconv.TryParseInt(raw)` | Match the Result. Int is checked signed 64-bit. Integer division truncates toward zero. Numeric promotion is explicit. |
| Measure a string | `Len(s)` or `text.ByteLen(s)` | Count Unicode code points or UTF-8 bytes respectively. Neither counts grapheme clusters. |

## Packages and contracts

One directory forms one package. The entry loads sibling `.nutria` files. Keep alternative programs and negative examples in separate directories. Use lowercase package names. Import each dependency in the file using it, e.g. `import collections/list` binds `list`. Local imports stay below the entry root. Keep the import graph acyclic.

Choose a contract for the promise the helper can keep. Standard `List`, `Dict`, `Set` and `Tuple` contracts check only the outer kind. Inspect individual elements arriving from data. An argument contract checks the incoming value. A return contract requires the correct value on every reachable return path. Use the exact declared record or enum type. A similarly shaped record from another package is distinct.

Use qualified enum variants. To detect newly added variants, match a parameter with an explicit enum contract and cover every variant without a fallback. A local assigned directly from a variant may lack that proof. Use a final `else` for dynamic subjects and tuple patterns. Tuple slots permit literals, variants or `_`. Use guards on type or tuple cases. Do not attach guards to bare enum, literal or Result arms.

## Collections and ownership

- Use `[]` for a List, `{}` for a Dict and `set.New()` for an empty Set. Dict keys and Set members are Int, Bool or String. Dict and Set iteration follows insertion order.
- Test presence with `key in d` even when the stored value may be null. Use `dict.Get(d, key, fallback)` for absent keys. A missing indexed read fails. Use `!in` without a space between the two tokens.
- Call `list.Append(xs, x)` as a statement. It mutates the existing List. Assignment to `xs[i]` requires an existing slot. Use `list.Slice(xs, 0, Len(xs))` for an independent outer list.
- Avoid resizing a list or adding a new dictionary key during traversal of that same collection, including via aliases. Never call `set.Add` while traversing that Set. Build a separate result when changing shape.
- Avoid direct collection equality. Assert lengths and selected elements, or compare a deliberate scalar projection. Use `test.Equal(actual == expected, true)` only for values with defined equality.

## Results

Use `import core/result` to construct `result.Success(value)` or `result.Failure("bad_input", message)`. Return either from a helper with a `Result` return contract. A Result has no implicit propagation or unwrapping. Handle both arms. For example, inside a function with `import strconv` and `import os/cli` use

```nutria
match strconv.TryParseInt(raw) {
    ok(n) -> Println(n)
    err(code, message) -> cli.Fail(code + " " + message)
}
```

Avoid bare calls returning Result, comparing Results with `==`, or reading the wrong side. A success can carry null. Use stable codes for decisions and messages for people.

For exact behavior consult the [specification](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/spec.md), [matching rules](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/match.md) and [CLI guide](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/cli-workflow.md) at the target revision.
