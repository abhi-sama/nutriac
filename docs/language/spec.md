# The Nutria Language Specification

**Language version: v0.51.0.** This reference describes the released language, not planned features. The [Quickstart](https://nutrialang.org/quickstart/) teaches the first program, and [Effective Nutria](https://nutrialang.org/effective-nutria/) covers idioms. The [runtime reference](runtime.md) covers library functions and resource limits. The organization of this page is inspired by the [Go language specification](https://go.dev/ref/spec).

Terminal input and display are documented in the [REPL guide](repl.md).
The REPL is a native tool, not additional language syntax.

## Notation

Selected productions use EBNF: quoted strings are literal tokens, `|` separates alternatives, `[ X ]` means optional, and `{ X }` means zero or more occurrences. These productions describe the forms discussed here; they are not a complete grammar. Newline rules and restrictions on names and values are stated in prose.

## Source text and tokens

Source is UTF-8. The scanner ignores an initial byte-order mark and normalizes CRLF and CR to LF. Identifiers start with a Unicode letter or underscore, followed by Unicode letters, Unicode decimal digits, or underscores. Names are case-sensitive. The single name `_` discards a value and cannot be read.

A newline or semicolon separates statements. A closing brace or end of file can also end a statement. Newlines are allowed after binary operators, inside delimited lists when the grammar expects another item or delimiter, and before a block's opening brace. Line comments start with `//`. Block comments use `/* … */`, cannot nest, and preserve newlines for statement separation.

The lexer reserves these **19 canonical words globally**, plus the deprecated alias `ret`:

| Kind | Words |
|---|---|
| Active syntax | `pkg`, `import`, `as`, `fun`, `let`, `return`, `if`, `elseif`, `else`, `for`, `break`, `continue`, `match` |
| Literal values | `true`, `false`, `null` |
| Reserved, not implemented | `pub`, `class`, `assert` |

**Contextual keywords:** `case`, `test`, `record`, `enum`, and `in` have special meaning only in specific syntax. For example, `record` introduces a record at package scope, but `let record = 42` is valid inside a function. The legacy spelling `rec` remains accepted in declarations and as an ordinary identifier. `ok` and `err` are labels inside a Result match, not reserved names.

Numeric literals use ASCII decimal digits. Floats have a fractional part, a decimal exponent, or both. A fractional part requires digits on both sides of the dot. A leading sign is an operator, not part of the numeric token. There are no single-quoted character literals.

### String literals

An ordinary string uses double quotes with Go-style escapes; physical line breaks are not allowed in that form. The decoded string must be valid UTF-8. Byte escapes can form a multibyte code point together, but cannot produce an invalid string. A raw multiline string uses three double quotes and consumes whole content lines until the closing delimiter.

```ebnf
RawMultiline = TripleQuote { HorizontalSpace } LF
               { ContentLine LF }
               { HorizontalSpace } TripleQuote .
TripleQuote  = U+0022 U+0022 U+0022 .
```

`HorizontalSpace` is a space or tab. A content line cannot begin with a triple quote after optional horizontal space: that sequence closes the literal. Characters after the closing delimiter on the same line are ordinary source. The literal counts as one string token, so internal newlines do not separate statements.

The spaces and tabs before the closing delimiter define a prefix removed from every content line. A nonblank line lacking exactly that prefix is invalid. An all-whitespace line lacking the full prefix contributes an empty line. If a line has the full prefix, whitespace after it is kept. The line breaks adjacent to either delimiter are excluded; adding an empty content line can include an initial or final LF. Physical CRLF and CR are normalized before this rule applies.

Backslashes and braces are literal. There is no escape processing, interpolation, or line continuation in this form. Both forms produce a `String` and can be passed to library calls such as `text.Format`. See the [raw multiline string guide](runtime.md#raw-multiline-strings) and the [runnable prompt](https://play.nutrialang.org/?example=multiline_prompt).

## Packages and imports

A source file starts with `pkg name`. The package name matches `[a-z][a-z0-9_]*`. A directory is one package. Running a `.nutria` entry loads sibling `.nutria` files in lexical filename order; explicitly running a legacy `.nu` entry instead selects sibling `.nu` files. An executable package is named `main` and declares one zero-parameter `Main`. The entry function cannot declare a return contract or use `return expression`, even in a branch that does not execute. Falling through or using a bare `return` completes normally; use `cli.Fail` (from `os/cli`) to report failure.

Imports follow the package clause and precede declarations and tests. A path is written as identifiers separated by slashes (such as `enc/json`), or as a quoted string. The default alias is the last path component; `as Name` overrides it. Grouped imports accept commas, newlines, or semicolons between entries. Aliases are file-scoped. Local path resolution stays below the entry program's root; absolute paths, parent segments, escaping imports, and import cycles are rejected.

Package-level functions whose names begin with an uppercase Unicode letter are exported. Other functions are package-private. There are no global variable declarations or initializers, and importing a package does not call its functions.

## Values and collections

Values have runtime types. `Int` is a checked signed 64-bit integer; `Float` is finite IEEE 754 binary64; `Bool` is `true` or `false`; `String` is text indexed by Unicode code point. `null` is a distinct scalar. `List`, `Dict`, and `Set` are collection types. Result values, functions, ranges and library handles are not interchangeable with any of those types.

Lists use `[a, b]`. Dictionaries use `{key: value}`, sets use `{a, b}`, and `{}` denotes an empty dictionary. Dictionary keys and set members are integers, Booleans, or strings. Dictionaries and sets iterate in insertion order. Duplicate dictionary literal keys are errors; duplicate set members collapse.

String and list indices are zero-based; an invalid index is an error. String indexing returns a one-code-point string without normalization. A missing dictionary key is an error on indexed read; use `dict.Get` for an explicit fallback. List and dictionary assignments and arguments share the underlying collection. Indexed writes replace an existing list slot or insert or replace a dictionary entry. List indexing never grows the list: index `Len(xs)` is out of bounds. Inserting a new dictionary key or changing a list's length during iteration over that collection is an error, including through an alias. Updating an existing entry is allowed and a collection loop reads the new value if it has not yet visited the entry.

With `import collections/list`, `list.Pop(xs)` removes and returns the last item in place. It stops at the call site if the list is empty. `list.TryPop(xs)` makes the same change but returns a Result: `ok(item)` on success or `err("empty_list", message)` if empty. A removed null is `ok(null)`. Both operations reject popping from a list currently being iterated or sorted, including through an alias. See the [stack example](../../examples/list_stack) or [run it in the Playground](https://play.nutrialang.org/?example=list_stack).

With `import collections/set`, `set.New()` creates an empty set. `set.Add(s, member)` updates the shared set and returns true if inserted, false if already present. Any `Add` during iteration over the same set is an error, including duplicate adds and calls through aliases. `set.Contains(s, member)` is read-only and allowed during iteration.

`set.FromList(xs)` builds a new set without changing the list. The first occurrence of each value determines its position. It charges one execution step per list item before scanning, including duplicates. An unsupported member is an error at the call site and its zero-based index is reported.

## Declarations, scope, and functions

```ebnf
LetDecl      = "let" ( identifier | TupleBinding ) "=" Expression .
TupleBinding = "(" identifier "," identifier { "," identifier } [ "," ] ")" .
FunctionDecl = "fun" identifier Parameters [ ContractName ] Block .
Parameters   = "(" [ Parameter { "," Parameter } [ "," ] ] ")" .
Parameter    = identifier [ ":" ContractName ] .
ContractName = identifier [ "." identifier ] .
```

A `let` requires an initializer. Its binding is visible after the initializer, through the end of its lexical block. Parameters, loop bindings, and match bindings are local to their scopes. Each loop iteration has a fresh block scope. A local declaration must not shadow a visible local or an import alias in that file; disjoint blocks can reuse names. Reads and writes of unresolved local names are rejected before ordinary execution.

In a source block, `let (...)` can group newline-separated declarations, one
initialized name per entry:

```nutria
let (
    start = 3
    next = start + 1
)
```

Entries behave like consecutive `let` statements. Initializers run once, top
to bottom; declarations stay visible through the end of the enclosing block.
The formatter preserves explicit groups and does not group separate declarations.
Tuple unpacking remains a separate statement.

Plain `=` updates an existing local binding, replaces an existing list slot, or inserts or replaces a dictionary entry. Compound assignments (`+=`, `-=`, `*=`, `/=`, `%=`, `&=`, `^=`, `|=`, `<<=`, `>>=`) require an existing target. For an indexed compound assignment, the collection and index or key are evaluated once, in that order. The old value is read before evaluating the right-hand side. For either kind of list assignment, the index must be in bounds before evaluating the right-hand side and again at the write. If the operation fails, it writes no replacement; prior effects are not undone.

Calls require the declared arity. Optional parameter contracts accept `Int`, `Float`, `Bool`, `String`, `List`, `Dict`, `Set`, `Tuple`, an imported `datetime.Timestamp`, or a declared record or enum. The contract applies to the incoming argument, before the body runs; it does not restrict later reassignment. Collection and tuple contracts check only the outer type. Named contracts require the exact declaration, not another type with the same name or fields. An exported type can be qualified with a local import name, such as `geometry.Point`. There is no implicit conversion or generic element contract.

Named functions and record methods may declare an optional return contract after the closing parameter parenthesis, with no colon: `fun Sign(n: Int) Int { … }` or `fun Point::Sum(self) Int { … }`. Return contracts accept the parameter contract types plus `Result`. Both a successful and a failed Result satisfy `Result`; no payload checks or implicit wrapping apply. No other contract accepts null.

A return contract is enforced on execution, after the return expression is evaluated. A value of the wrong type produces N3028 at `return`. A bare `return` also produces N3028 there; falling through produces N3028 at the function or method's closing brace. `nutria check` validates the declaration and rejects provable mismatches for built-in, record, enum, and timestamp return contracts. It also rejects a bare `return` in a contracted declaration and provable simple fallthrough at the closing brace. It does not require proof that every execution path returns: opaque calls, dynamic branches, loops, and values whose kind cannot be established retain runtime checks. Unannotated functions retain their existing behavior. Anonymous functions cannot declare a return contract.

An anonymous `fun(parameters) { … }` can be called locally or used as a callback. It snapshots the surrounding local scalar values it uses when it is created. Captured names are read-only. Non-scalar captures fail when the closure is created. A closure cannot be returned or stored inside a collection. `nutria check` can reject returns of closure literals and locals bound directly to them while the binding is still known. Returns through aliases or reassigned locals are checked at runtime.

## Records and methods

```ebnf
RecordDecl    = ( "record" | "rec" ) identifier "{" [ Field { "," Field } [ "," ] ] "}" .
Field         = identifier [ ":" ContractName ] .
RecordLiteral = TypeName "{" [ [ "..." Expression "," ] FieldValue { "," FieldValue } [ "," ] ] "}" .
TypeName      = identifier [ "." identifier ] .
FieldValue    = identifier ":" Expression .
MethodDecl    = [ "fun" ] identifier "::" identifier "(" "self" { "," Parameter } [ "," ] ")" [ ContractName ] Block .
```

At package scope, `record` introduces a named record; it remains a valid identifier elsewhere. The legacy declaration spelling `rec` is deprecated but accepted. The formatter canonicalizes it to `record` only in declaration heads, leaving identifiers and literals unchanged. Methods use the same `fun` introducer as free functions: `fun Point::Sum(self)`. The legacy spelling without `fun` remains accepted and the formatter migrates it in declaration heads. `::` is one adjacent token used only to declare methods. Package and method selection still use `.`. A record name beginning with an uppercase Unicode letter is exported. For example, `Point { x: 3, y: 4 }` constructs a local record, and `geometry.Point { x: 3, y: 4 }` constructs an imported one.

Without a base, a literal supplies every field exactly once. There are no defaults or positional constructors. Field expressions evaluate in the order written. A field annotation accepts the same contracts as a parameter and is checked during construction. A cycle of required record-typed fields is invalid: `record Node { next: Node }` has no constructible leaf, and a cycle through several record declarations is invalid for the same reason. A field such as `children: List` does not form a required record edge and can be initialized with `[]`. Parenthesize an empty literal used directly in a control header, where its braces could otherwise start the body.

`Point { ...p, x: 10 }` creates a new `Point` without changing `p`. The type
name is required. The single base expression comes first and is evaluated
once. Its value must belong to the exact named record declaration, not just
have the same fields. Then one or more overrides evaluate in source order
and satisfy the ordinary field contracts. Fields not overridden keep their
existing values, so mutable collections in them are still shared. Unknown
and duplicate field names are rejected before execution. `nutria check` also
rejects a provably wrong base (for example a different record literal or a
local still known to hold one); uncertain types are checked at runtime
before any override runs. The shallow copy charges one step per record
field, in addition to the evaluated expressions. `...` is only available
as a record base, not as a general spread operator.

Fields are public and read-only even inside a method. Reassigning a local holding a record does not change the old record. Collections stored in fields are shared, not copied or frozen. Records are not dictionary keys or set members. Private fields and operator overloading are not supported by this slice.

Only the defining package can declare methods, including in another file. Methods follow function export rules. A method name must not duplicate a field or method of the same record. Its first parameter must be spelled `self` and must not have a type annotation; a call like `p.Sum()` supplies it automatically. The caller supplies only the remaining arguments. Method values such as `p.Sum` are not supported.

Records from different declarations are unequal. For values from the same declaration, `==` compares each field using scalar equality or recursively compares records and tuples. Non-comparable field values fail with the field path even if an earlier field differs; there is no implicit collection comparison. `!=` negates a successful comparison. Record comparison charges one step for each visited field pair and enforces a nesting limit.

## Tuples

```ebnf
TupleLiteral = "(" Expression "," Expression { "," Expression } [ "," ] ")" .
```

A tuple is a first-class ordered value with two or more read-only slots. Slots can hold values of different runtime types. `(3, 9)` constructs a tuple; `(3)` groups an expression. Empty and singleton tuples are not supported. Slot expressions evaluate once, left to right. Collections in slots are shared, not copied or frozen; an anonymous closure cannot be stored in a slot.

`let (low, high) = bounds` evaluates its initializer once. It requires a tuple with exactly as many slots as the pattern, and checks before binding any names. Each `_` skips one slot. Ordinary lexical scope and redeclaration rules apply. Tuples can contain tuples, but unpacking patterns are one level only. Tuples are not indexable, iterable, dictionary keys, or set members.

A `Tuple` contract or `case Tuple` checks only the outer type, not length or slot types. There are no tuple-shaped contracts. For exact-length matching, see [tuple cases](#tuple-cases).

Tuples of unequal length are unequal. For equal lengths, `==` compares slots in order using existing scalar equality and recursively compares tuples and records. A tuple and a non-tuple are unequal. Unsupported slot values stop with their zero-based path even if an earlier slot differs. Each visited slot pair charges one step; recursive comparison is bounded. `!=` negates a successful comparison. Tuples have no ordering or implicit JSON encoding.

See the [tuple example](../../examples/tuples) or [run it in the Playground](https://play.nutrialang.org/?example=tuples).

## Expressions and operators

From tightest to loosest:

| Level | Operators |
|---|---|
| Postfix | Call, member selection, subscript |
| Unary | `!`, `+`, `-`, `~` |
| Multiplicative | `*`, `/`, `%` |
| Additive | `+`, `-` |
| Shift | `<<`, `>>` |
| Bitwise | `&`, then `^`, then `\|` |
| Range | `..`, `..<` |
| Ordering | `<`, `<=`, `>`, `>=` |
| Membership | `in`, `!in` |
| Equality | `==`, `!=` |
| Boolean | `&&`, then `\|\|` |

Binary operators at the same level associate left to right, except membership. Unparenthesized repeated membership and mixed ordering/membership comparisons are rejected. An expression of the form `start..end..step` specifies the step explicitly. Numeric operations do not promote integers to floats. Integer division truncates toward zero; overflow and division by zero fail. Scalar equality does not coerce types, and collections have no implicit deep equality. Boolean operators short-circuit and require Boolean values when their operands are evaluated.

Bitwise operators act on `Int`. Shift counts must be between 0 and 63 inclusive. Right shift preserves the sign; left shift reports overflow rather than wrapping.

### Membership

`value in container` returns a Bool; `value !in container` negates a
successful membership result. In infix position, `in` is contextual and
`!in` must be contiguous. Elsewhere `in` remains a valid identifier (also
in declarations, member selectors and prefix negation `!in`). Both operands
are evaluated once, left to right.

- List and Tuple: visit elements in order, comparing with ordinary `==`;
  stop on the first match. Equality errors are not suppressed.
- Dict and Set: test keys or elements without retrieving a value, including
  dictionary keys whose value is null. Invalid keys are errors.
- String: case-sensitive substring search; both operands must be Strings.
  Each operand must be at most 1 MiB in UTF-8 bytes, checked before any
  substring shortcut. Within that limit the empty string matches every
  String. No Unicode normalization.
- Range: require an Int needle and the existing valid Int range. Inclusive,
  half-open and stepped ranges use the same membership as iteration;
  membership is computed without expanding the range.

Membership has no external effects or mutation of its own. Operand effects,
comparison errors and budget checks remain observable. Enum values can be
searched in Lists and Tuples; enum types, records and Results are not
membership containers. The checker infers Bool and rejects provably
incompatible operand kinds, including proven non-Int range endpoints
and steps at range construction, without adding range-based index proofs.

## Control flow

```ebnf
IfStmt  = "if" Expression Block { "elseif" Expression Block }
          [ "else" Block ] .
ForStmt = "for" ( Expression
          | identifier [ "," identifier ] ":=" Expression ) Block .
RetStmt = ( "return" | "ret" ) [ Expression ] .
```

Conditions must be Boolean. A conditional loop reevaluates its condition before each iteration; a collection loop evaluates its input once. A list or string can yield a value or an index and value; a dictionary yields its key or key and value. Sets, ranges, and stream loops take one binding. An inclusive integer range `start..end` defaults to a step of 1 or −1 toward the endpoint and includes it when the step lands on it. An explicit step must be nonzero and point toward the endpoint. A half-open integer range `start..<end` includes the start, excludes the end, and always ascends by one. It yields no values when the start is at or above the end. Its two bounds evaluate once, left to right. It does not take a third operand.

`break` ends the innermost loop in the current function; `continue` advances it. Neither is legal outside a loop. `return` returns from the current function. The deprecated spelling `ret` is accepted with identical semantics; the formatter migrates it to `return`. Both spellings are reserved, so a previously valid identifier named `return` must be renamed. A bare `return` or falling off the end returns `null`; the final expression is never an implicit result. The checker rejects provably unreachable statements, for example a statement after an unconditional `return` in the same block.

### Ordinary match

The subject is evaluated once. Arms are considered in the written order, without fallthrough. Ordinary matches require a final `else` unless the enum coverage rule below applies. Literal cases use scalar equality. Type cases check the outer type, can bind the value locally, and can have a Boolean `if` guard evaluated only after that type matches. Provably unreachable cases are rejected. A match is a statement, not an expression.

```nutria
pkg main

fun Main() {
    let value = 7
    match value {
        case 0 { Println("zero") }
        case Int(n) if n < 10 { Println("small integer") }
        case Int { Println("integer") }
        else { Println("other") }
    }
}
```

### Compact match arms

A single simple statement can replace any brace-delimited arm using `->`.
Value, type, guarded, tuple, enum, `else`, and Result arms all support this
form; compact and block arms can be mixed. The contiguous arrow and start of
its statement must be on the final physical line of the pattern or guard.
Normal expression continuations (such as multiline call arguments) are still
allowed. A newline, semicolon, or closing match brace ends the arm.

```nutria
match command {
    case "increment" -> count += 1
    case "decrement" -> count -= 1
    case "reset" {
        count = 0
        NotifyUser()
    }
    else -> Println("Unknown command")
}
```

Allowed statements are calls, existing assignments (including indexed and
compound assignments), explicit `return`, `break`, or `continue` where
otherwise legal. An arrow does not introduce a value-producing expression;
use `-> return value` rather than `-> value`. Local declarations, nested
control flow and multiple statements require the existing brace form; `-> {`
is not an alternate block syntax. Scoping, coverage, failure modes, effects,
evaluation order and metered work are identical to a one-statement block.
The formatter preserves the chosen arm form.

### Tuple cases

A case can match a flat tuple pattern of two or more slots. Each slot is a
scalar literal, a qualified enum variant, or `_` (match exactly one value without
binding it). A non-tuple or a tuple of a different length does not match. Slots
are checked left to right, stopping at the first mismatch. Each slot uses the
same rules as an ordinary literal or variant case; there is no tuple equality
operation. A different enum is ordinarily a mismatch. For an inline tuple
subject and a pattern of the same length, a variant from another enum in a
slot proved to have a specific enum type by an explicit parameter or read-only
field contract is diagnosed before execution. Nested patterns, rest patterns,
and named bindings are not supported.

An optional Boolean guard runs only after all slots match. A false guard
continues to the next arm. A match with any tuple case requires a final `else`,
even when a wildcard pattern covers every tuple of a particular length.
An earlier unguarded case that fully covers a later tuple case makes the later
case unreachable. A guarded case does not prove coverage.

### Enums and exhaustive matches

```ebnf
EnumDecl    = "enum" identifier "{" identifier { "," identifier } [ "," ] "}" .
VariantName = identifier "." identifier [ "." identifier ] .
```

An enum is a named, closed set of distinct values. Its nonempty list of variants has no payloads, and names must be unique. `enum` is contextual at package scope; it remains available as an identifier elsewhere. An enum beginning with an uppercase Unicode letter is exported with all its variants. A lowercase enum is package-private. Write `Event.Retry` locally or `jobs.Event.Retry` through an import. A declaration name by itself is not a value.

Enum contracts can annotate function and method parameters and returns, and record fields. They accept only values from the named declaration, including when another package defines an enum with the same spelling. Enums are values, not strings or integers; translate external text or JSON explicitly. Within an enum, `==` tests identity and `!=` negates it. Comparing two different enum types is an error, including inside record and tuple equality. A variant expression costs one execution step, like a scalar literal. Enum values have no ordering, implicit JSON representation, dictionary-key support, or set membership in this slice.

```nutria
pkg main

enum Event { Start, Retry }

fun Describe(event: Event) String {
    match event {
        case Event.Start { return "start" }
        case Event.Retry { return "retry" }
    }
}

fun Main() {
    Println(Describe(Event.Retry))
}
```

An enum case matches only that exact variant; another enum or a non-enum value is a miss at runtime. When an explicit contract proves the subject is a particular enum, incompatible cases are rejected as unreachable. For such a subject, list every variant or supply a final `else`. With no `else`, adding another variant makes the match fail checking. A subject without a known contract still requires `else`, even if the arms name all members of one enum. A direct call to a named function with an explicit enum return contract (including an exported imported function) proves its subject; a local initialized by such a call retains that proof until invalidated by a possible write. A direct assignment such as `let event = Event.Start` does not supply a contract. Indirect calls through function values and method calls do not supply this proof. A potentially type-changing reassignment can invalidate a parameter or receiver proof, including through branches and loops. Field proofs use a known record receiver and its read-only field contract. Variant cases do not take guards or bind names.

### Result match

`result.Success(value)` and `result.Failure(code, message)`, imported
from `core/result`, construct the same Result type as native Try APIs.
Success accepts exactly one storable value (including null); nested Results
are explicit, and aggregate values are shared rather than copied. Failure
takes two Strings: a 1–64 character ASCII lowercase snake_case code
(starting with a letter, with single underscores separating nonempty
alphanumeric parts) and a message preserved verbatim. Invalid arguments
stop execution; invalid literal codes are rejected under `nutria check` (N3039).
A Result is not evidence of native origin or authorization. As with other
value returns, `Main` cannot return a Result.

A Result match requires exactly one `ok(value)` arm and one `err(code, message)` arm, in either order. It cannot mix Result arms with ordinary arms. A successful Result may contain `null`. A fatal diagnostic is not a Result and does not enter the error arm.

A bare expression statement that evaluates to a Result stops with N3029, for both success and failure. Match, store, pass, or return the value to use it; write `let _ = expression` or `_ = expression` to intentionally discard it. The expression runs exactly once before the runtime check, so completed effects are not undone. `nutria check` does not diagnose this, and the interactive prompt still displays a top-level Result rather than discarding it.

A Result is never equal to its payload, and `null` does not mean failure. So `==` and `!=` with a Result on either side, or on both, stop with N3040 instead of returning a Bool. This applies to `ok` and `err` alike, and to `in` when it compares a List or Tuple item. Use `match`, or `result.Ok`, `result.Value` and `result.Code` from `core/result`:

```nutria
let port = strconv.TryParseInt(raw)
if result.Ok(port) && result.Value(port) == 8080 { Println("default port") }
```

`--check` reports N3040 when an operand is known to be a Result: a call to a standard function documented to return one, a call to a function with a `Result` return contract, or a local that still holds such a value.

```nutria
pkg main

import strconv

fun Main() {
    match strconv.TryParseInt("42") {
        ok(n) { Println(n) }
        err(code, message) { Println(code, message) }
    }
}
```

## Tests, diagnostics, and host effects

The native CLI can use [effect inspection](effects.md) to summarize
possible program effects without executing it. The
[collection transform APIs](experimental-parallel.md) expose sequential
Map/Filter and explicit ParallelMap/ParallelFilter. Explicit parallel
requests preserve source order, verify callback effects and scalar
eligibility, and may execute sequentially. They are script APIs; embedding
and REPL reject explicit parallel requests, and WASM runs a guarded
sequential fallback. There is no automatic parallelization.

A package may declare `test "description" { … }` blocks. One seeded parameter `(n: Int)` generates seeded Int inputs. An explicitly exhaustive property declares one or more finite domains with `:=`: signed literal integer ranges, `Bool` (false then true), or a local/imported enum (variants in declaration order). The Cartesian product runs in parameter order, rightmost parameter advancing first. Empty ranges, invalid domains, mixed seeded/exhaustive parameters, and products exceeding 256 cases are rejected before execution (`N2011` for invalid domains); cardinality is checked without generating cases. Each exhaustive case must reach an assertion or fail with `N5003`, even if another case asserted. Seeded properties instead fail if no input reaches an assertion. Seeded assertion failures can report a smaller input without replacing the original replay. An ordinary run parses but does not execute tests. `nutria test` discovers tests in the entry package, not its imports. See [testing](testing.md) for isolation, declared fixtures, and exact-value replay.

`nutria check` parses and checks names without running the program. The legacy `nutria --check` form remains supported. It skips test bodies unless `--tests` is also given. Direct calls to named Nutria functions in the current package or a local import are also checked for argument count (`N3025`). Calls through values and methods use the same code if the count is wrong at runtime; this check does not infer their targets or validate general standard-library arity. The checker also reports N3027 for incompatible literal operands to `+`, `-`, `*`, `/`, and `%`. It does not evaluate arithmetic, generally diagnose incompatible operands inferred through variables, or report division by zero or overflow ahead of execution. Missing fields and methods report N3026 at the member name. The checker catches them while the receiver is known to hold a particular record, including from an explicit contract. A potentially type-changing reassignment can invalidate that knowledge. The checker also rejects provable mismatches with named record, enum, and `datetime.Timestamp` contracts at arguments, record fields, and returns, and with built-in return contracts. Built-in return proofs use known outer kinds from literals, typed parameters, direct local bindings, resolved field and return contracts, and simple operators when their operand kinds establish a result kind. Reassignment and potential loop writes discard stale facts. List, Dict, Set, and Tuple proofs concern only the outer kind; built-in parameter and field contracts remain runtime-checked. It recognizes direct calls to standard datetime `Parse` and `Now` as returning a timestamp on success, and `TryParse` as returning a Result, without evaluating inputs, accessing the clock, or inferring a Result payload type. It does not infer return types from unannotated function bodies; values it cannot prove are still checked at runtime. It also checks statically resolved `text.Format` calls with literal templates for malformed placeholders and the wrong number of values. Dynamic errors are checked when their operations are evaluated. Ordinary bad input can be returned by a `Try` API; exceeding a resource or permission boundary can still be fatal. See [diagnostics](diagnostics.md) for formats and source locations.

Native CLI HTTPS, host environment reads, and file reads require explicit runner grants. Data file grants name exact paths relative to the entry script directory. Go embedding uses host-supplied adapters and per-run grants instead, including [explicitly registered Go callbacks](host-adapters.md); the Playground cannot access the host filesystem, environment, or live network. Host stdin is exposed through dedicated native APIs, not through the Playground. Execution and input limits remain in force even when a capability is granted. These controls are not a sandbox for hostile code. See [network access](network.md) and the [runtime reference](runtime.md) for the capability and limit details.
