# Tuples

A tuple groups two or more values into one ordered value. A function can
return a tuple, and callers can pass or store it like other values.
Use a record when the fields need names.

```nutria
fun width(bounds: Tuple) {
    let (low, high) = bounds
    return high - low
}
```

`(3, 9)` constructs a tuple. `(3)` is still grouping, not a singleton.
Empty and one-slot tuples are not supported. A trailing comma is allowed
after the second or a later slot. Slots can have different runtime types
and evaluate once, from left to right. Slots are read-only, not deep-frozen;
a list or dictionary inside a tuple keeps its normal sharing behavior.
Tuple slots cannot hold a closure directly.

`let (low, high) = bounds` evaluates the initializer once and requires
a tuple with exactly two slots. Use `_` to skip a slot without binding it.
A wrong type or slot count stops at the declaration before introducing
any names. The usual lexical scope and shadowing rules apply. Nested
tuples are values, but a single unpacking declaration handles only one
level. Indexing and iteration are not supported.

A [tuple case](match.md#tuple-cases) matches the exact number of slots.
Unlike unpacking, a case skips non-tuples and the wrong length. Use scalar
literals, qualified enum variants, or `_` for an ignored slot. Tuple cases
can have a Boolean guard and require a final `else`.

`Tuple` is an outer-type contract, like `List`. It does not check arity
or element types. Contract failure at a function call points to the
argument. `case Tuple` checks the same outer type without unpacking it.

`==` and `!=` compare lengths, then corresponding slots. Different lengths
are unequal. Matching lengths use the ordinary scalar and recursive
record/tuple equality rules, with no coercion or implicit deep equality
for collections. An unsupported slot reports its zero-based path, even
if a previous slot differed. Ordering, tuple dictionary keys and set
members, and implicit JSON encoding are not provided.
