#!/bin/sh
# Run from any directory with the Tree-sitter CLI installed.
set -eu
cd "$(dirname "$0")"
fixture=$(mktemp -d "${TMPDIR:-/tmp}/nutria-highlight-test.XXXXXX")
trap 'rm -rf "$fixture"' EXIT
cp ../fixtures/highlights.nutria "$fixture/main.nutria"
tree-sitter parse --quiet "$fixture/main.nutria"
tree-sitter query ../zed/languages/nutria/highlights.scm "$fixture/main.nutria" > "$fixture/captures"
test "$(grep -c 'keyword.*text: `case`' "$fixture/captures")" = 4
printf '%s\n' 'PASS: only the four ordinary arm heads highlight as case keywords'
for op in '~' '<<=' '>>=' '&=' '^=' '|=' '&' '^' '|' '<<' '>>'; do
    grep 'operator' "$fixture/captures" | grep -F "text: \`$op\`" >/dev/null
done
printf '%s\n' 'PASS: all bitwise and compound operators tokenize for highlighting'

cat > "$fixture/guard.nutria" <<'NUTRIA'
pkg main
fun Main() {
    match 7 {
        case Int(n) if n < 2 && Read({"case": n}) { Println(n) }
        case Int(n) { Println(n) }
        else {}
    }
}
NUTRIA
tree-sitter parse --quiet "$fixture/guard.nutria"
tree-sitter query ../zed/languages/nutria/highlights.scm "$fixture/guard.nutria" > "$fixture/guard-captures"
test "$(grep -c 'keyword.*text: `case`' "$fixture/guard-captures")" = 2
test "$(grep -c 'keyword.*text: `if`' "$fixture/guard-captures")" = 1
printf '%s\n' 'PASS: a guard preserves highlighting for its case and following arms'

cat > "$fixture/ranges.nutria" <<'NUTRIA'
pkg main
fun Main() {
    for i := 0..<3 { Println(i) }
    for i := 0..3 { Println(i) }
}
NUTRIA
tree-sitter parse --quiet "$fixture/ranges.nutria"
tree-sitter query ../zed/languages/nutria/highlights.scm "$fixture/ranges.nutria" > "$fixture/range-captures"
grep 'operator' "$fixture/range-captures" | grep -F 'text: `..<`' >/dev/null
grep 'operator' "$fixture/range-captures" | grep -F 'text: `..`' >/dev/null
printf '%s\n' 'PASS: half-open and inclusive ranges are distinct operator tokens'

cp ../../examples/multiline_prompt/main.nutria "$fixture/multiline.nutria"
tree-sitter parse --quiet "$fixture/multiline.nutria"
tree-sitter query ../zed/languages/nutria/highlights.scm "$fixture/multiline.nutria" > "$fixture/multiline-captures"
test "$(grep -c 'capture: string, start:' "$fixture/multiline-captures")" = 2
printf '%s\n' 'PASS: triple-quoted prompts and inline call arguments each have one string capture'

cat > "$fixture/records.nutria" <<'NUTRIA'
pkg main
record Point { x: Int }
rec Old { x: Int }
fun Point::X(self) { return self.x }
Old::X(self) { ret self.x }
fun rec() { ret 1 }
fun record() { ret 2 }
fun Main() {
    let rec = Point { x: rec() }
    let record = Old { x: record() }
    Println(rec.X())
}
NUTRIA
tree-sitter parse --quiet "$fixture/records.nutria"
tree-sitter query ../zed/languages/nutria/highlights.scm "$fixture/records.nutria" > "$fixture/record-captures"
test "$(grep -c 'keyword.*text: `rec`' "$fixture/record-captures")" = 1
test "$(grep -c 'keyword.*text: `record`' "$fixture/record-captures")" = 1
test "$(grep -c 'keyword.*text: `return`' "$fixture/record-captures")" = 1
test "$(grep -c 'keyword.*text: `ret`' "$fixture/record-captures")" = 3
grep 'operator' "$fixture/record-captures" | grep -F 'text: `::`' >/dev/null
test "$(grep ' - function.method,' "$fixture/record-captures" | grep -Fc 'text: `X`')" = 2
printf '%s\n' 'PASS: only declaration heads highlight as record or rec; :: is one token'

# Shared fixture covers the syntax introduced after the first Zed extension.
cp ../fixtures/current-syntax.nutria "$fixture/current.nutria"
tree-sitter parse --quiet "$fixture/current.nutria"
tree-sitter query ../zed/languages/nutria/highlights.scm "$fixture/current.nutria" > "$fixture/current-captures"
for entry in 'enum 2' 'rec 1' 'record 1' 'test 1' 'case 2' 'if 1'; do
    set -- $entry
    test "$(grep -c "keyword.*text: \`$1\`" "$fixture/current-captures")" = "$2"
done
for op in '...' ':=' '..' '+=' '::'; do
    grep 'operator' "$fixture/current-captures" | grep -F "text: \`$op\`" >/dev/null
done
printf '%s\n' 'PASS: current contextual declarations, tuple cases, guards and operators'

cp ../fixtures/highlight-names.nutria "$fixture/names.nutria"
tree-sitter parse --quiet "$fixture/names.nutria"
tree-sitter query ../zed/languages/nutria/highlights.scm "$fixture/names.nutria" > "$fixture/name-captures"
# Paths are colored as one unit, including slashes; normal division is an operator.
for path in 'io/text' 'collections/list' 'strconv' 'core/test' '"enc/json"'; do
    grep ' - string,' "$fixture/name-captures" | grep -F "text: \`$path\`" >/dev/null
done
for name in txt j; do
    grep ' - namespace,' "$fixture/name-captures" | grep -F "text: \`$name\`" >/dev/null
done
test "$(grep ' - function,' "$fixture/name-captures" | grep -Fc 'text: `double`')" = 2
grep ' - function.method,' "$fixture/name-captures" | grep -F 'text: `Add`' >/dev/null
grep ' - function,' "$fixture/name-captures" | grep -F 'text: `Add`' >/dev/null
test "$(grep ' - operator,' "$fixture/name-captures" | grep -Fc 'text: `/`')" = 1
test "$(grep ' - function,' "$fixture/name-captures" | grep -Fc 'text: `quotient`')" = 0
printf '%s\n' 'PASS: declaration and call names, grouped and aliased imports, division and comments'

# The editor grammar is intentionally not the validating parser, but all
# checked-in runnable examples must parse without recovery nodes.
find ../../examples -name '*.nutria' -print0 | xargs -0 tree-sitter parse --quiet
printf '%s\n' 'PASS: all example files parse without recovery'

cat > "$fixture/membership.nutria" <<'NUTRIA'
pkg main
fun Main() {
    let index = true
    let in = [true]
    Println(!index, !in[0], 1 in [1], 2 !in [1], config.in, in[0])
}
NUTRIA
tree-sitter query ../zed/languages/nutria/highlights.scm "$fixture/membership.nutria" > "$fixture/membership-captures"
test "$(grep -c 'operator.*text: `in`' "$fixture/membership-captures")" = 2
test "$(grep -c 'operator.*text: `!`' "$fixture/membership-captures")" = 3
printf '%s\n' 'PASS: membership operators highlight without swallowing identifiers'

cat > "$fixture/compact-match.nutria" <<'NUTRIA'
pkg main
fun Main() {
    match 7 {
        case Int(n) if n < 0 -> Println(n)
        case 1 -> total += 1
        case 2 { Println(2) }
        case 3 -> return
        else -> Println(
            "other",
        )
    }
    match r { ok(n) -> Println(n); err(code, msg) -> Println(msg) }
    match (1, 2) { case (1, _) if true -> obj.Method(1); else -> return }
    match state { case State.Idle -> return "idle"; case State.Running -> return "running" }
}
NUTRIA
tree-sitter parse --quiet "$fixture/compact-match.nutria"
tree-sitter query ../zed/languages/nutria/highlights.scm "$fixture/compact-match.nutria" > "$fixture/compact-match-captures"
test "$(grep -c 'operator.*text: `->`' "$fixture/compact-match-captures")" = 10
test "$(grep -c 'keyword.*text: `case`' "$fixture/compact-match-captures")" = 7
test "$(grep -c 'keyword.*text: `ok`' "$fixture/compact-match-captures")" = 1
test "$(grep -c 'keyword.*text: `err`' "$fixture/compact-match-captures")" = 1
test "$(grep -c 'function.*text: `Println`' "$fixture/compact-match-captures")" = 5
test "$(grep -c 'function.*text: `Method`' "$fixture/compact-match-captures")" = 1
printf '%s\n' 'PASS: compact/mixed arms and arrow highlighting'

cat > "$fixture/compact-expressions.nutria" <<'NUTRIA'
pkg main
record Point { x: Int }
fun Work(a) {
    match a {
        case 1 -> return Point { x: 1 }
        case 2 -> return fun(n){ return n }
        else -> return null
    }
}
fun Main(){ let xs=[0]; match 1 { case 1 -> xs[0] += 1; else -> Println(1) } }
NUTRIA
tree-sitter parse --quiet "$fixture/compact-expressions.nutria"
printf '%s\n' 'PASS: record and closure expressions in compact arms'
