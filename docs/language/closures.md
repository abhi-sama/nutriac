# Local closures

Use `fun(parameters) { ... }` to create a function without a name. Its return
value is explicit with `return`, and optional parameter contracts work as on
named functions. Bind it to a local, call it, or pass it as a callback:

```nutria
let field = "price"
let less = fun(a, b) { return a[field] < b[field] }
field = "quantity"
let sorted = list.Sorted(rows, less)
```

The comparator still reads `"price"`. When a closure is created, it snapshots
only the surrounding local variables it uses. Only scalars (`Int`, `Float`,
`Bool`, `String`, and `null`) can be captured. Captured names are read-only;
an attempted assignment is rejected before execution. A closure can declare
and update its own locals. Package functions and imports resolve as usual.

A collection can be a parameter, but not a captured value. For example, use
`let field = options["field"]` outside the closure, and capture the string
rather than the dictionary. There is no hidden deep copy. A non-scalar
capture fails when the closure is created, even if it is never called.

A closure cannot be returned or stored in a list, dictionary, or set.
REPL lines do not support closure literals yet. See the runnable
[sort example](../../examples/callback_closure).
