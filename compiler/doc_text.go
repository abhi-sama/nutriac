package compiler

//go:generate go run ../internal/cmd/gennativedocs

// languageExample introduces the syntax to a reader who knows other languages.
// Tests check, format and run it.
const languageExample = `// Each directory is one package. A program is package main, with Main().
pkg main

import (
    collections/list
    core/test
    strconv
)

enum Level { Low, Normal, High }

// Contracts are optional and checked at runtime. There are no field defaults.
record Reading { name: String, value: Int }

fun Reading::Grade(self) Level {
    if self.value > 10 {
        return Level.High
    } elseif self.value > 5 {
        return Level.Normal
    }
    return Level.Low
}

// Uppercase names are exported. Int and Float never mix implicitly.
fun Total(readings: List) Int {
    let sum = 0
    for reading := readings { sum += reading.value }
    return sum
}

fun Main() {
    let readings = []
    let seen = {"start": true} // A Dict; {1, 2} is a Set and (1, 2) a Tuple.
    for i, raw := ["4", "x", "12"] {
        // There are no exceptions. Try functions return a Result to match.
        match strconv.TryParseInt(raw) {
            ok(value) { list.Append(readings, Reading { name: raw, value: value }) }
            err(code, message) { Println("skipped", i, code) }
        }
        seen[raw] = true
    }
    let sorted = list.Sorted(readings, fun(a, b) { return a.value > b.value })
    Println(Total(readings), sorted[0].name, Len(seen))
    for i := 0..<Len(readings) { // Excludes the end; 0..3 includes it.
        match readings[i].Grade() {
            case Level.High { Println(readings[i].name, "is high") }
            else { continue }
        }
    }
}

// Run with: nutria test main.nutria
test "adds values" {
    test.Equal(Total([Reading { name: "a", value: 2 }]), 2)
}
`
