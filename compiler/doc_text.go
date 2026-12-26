package compiler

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

// standardDocs describes every standard package and export. The exports
// themselves come from the packages, and tests require the two to agree.
// Signatures use declaration syntax. A parameter or result without a type
// accepts any value or has a kind that no contract can name.
// Kept as data for release size.
const standardDocs = `
builtin // Functions available without an import.
	Len(value) Int // Count the code points in a String or the entries in a List, Dict or Set.
	Print(values...) // Write values to stdout with no separators or final newline.
	Println(values...) // Write values to stdout, separated by spaces and ending with a newline.
collections/dict // Read dictionary entries with a fallback.
	Get(d: Dict, key, fallback) // Return the value for key, or fallback if the key is absent.
collections/list // Change, copy, sort and transform lists.
	Append(xs: List, item) // Add item to the end of xs in place.
	Filter(xs: List, keep) List // Return the items for which keep(item) returns true.
	Map(xs: List, f) List // Return the result of f(item) for each item, in order.
	ParallelFilter(xs: List, keep) List // Filter with parallel workers. The callback must be provably pure.
	ParallelMap(xs: List, f) List // Map with parallel workers. The callback must be provably pure.
	Pop(xs: List) // Remove and return the last item. An empty list stops the program.
	Reverse(xs: List) List // Return a shallow copy in reverse order.
	Slice(xs: List, start: Int, end: Int) List // Return a shallow copy from start up to but excluding end.
	Sorted(xs: List, before) List // Return a stable sorted copy. before(a, b) returns true if a goes first.
	TryPop(xs: List) Result // Remove and return the last item, or err empty_list.
collections/set // Build and query sets.
	Add(s: Set, member) Bool // Add member in place. Return false if it was already present.
	Contains(s: Set, member) Bool // Report whether member is in s.
	FromList(xs: List) Set // Return a set of the items in first-seen order.
	New() Set // Return an empty set.
core/result // Inspect a Result without match.
	Code(result) String // Return the error code. A successful Result stops the program.
	Error(result) String // Return the error message. A successful Result stops the program.
	Ok(result) Bool // Report whether the Result is a success.
	Value(result) // Return the success value. A failed Result stops the program.
core/test // Make assertions. Only available while nutria test runs.
	Equal(got, want) // Fail unless two scalars have the same type and value.
	ExpectError(result, code: String) // Fail unless the Result is an err with this code.
datetime // Parse, format and compare timestamps.
	Between(start: datetime.Timestamp, end: datetime.Timestamp) // Return the exact signed duration from start to end.
	Compare(a: datetime.Timestamp, b: datetime.Timestamp) Int // Return -1, 0 or 1 if a is before, equal to or after b.
	DurationParts(duration) Tuple // Return the whole seconds and remaining nanoseconds.
	Format(t: datetime.Timestamp) String // Format with the original offset and time zone.
	FormatUTC(t: datetime.Timestamp) String // Format in UTC.
	Now() datetime.Timestamp // Return the current time in UTC.
	Parse(s: String) datetime.Timestamp // Parse RFC 3339 with an optional [Zone]. Bad input stops the program.
	Timestamp // An instant with its offset and optional time zone, for use in contracts.
	TryParse(s: String) Result // Parse like Parse, but return err for bad input.
enc/json // Decode and encode JSON.
	Dumps(value) String // Encode a value as JSON with sorted object keys.
	Load(path: String) // Decode a JSON file. A failure stops the program.
	Loads(s: String) // Decode a JSON String. A failure stops the program.
	TryLoad(path: String) Result // Decode a JSON file, or return err not_found, io_error or invalid_json.
	TryStdinItems(path: String) // Loop over stdin JSON items as Results. A path looks like "runs[].results[]".
glob // Match paths against glob patterns without reading files.
	Compile(pattern: String) // Compile a pattern of *, ?, [a-z] and **. A bad pattern stops the program.
	Match(glob, path: String) Bool // Report whether a compiled glob matches the whole path.
	TryCompile(pattern: String) Result // Compile a pattern, or return err invalid_pattern.
io/text // Read, search, split and format text.
	Contains(s: String, part: String) Bool // Report whether part occurs in s.
	Format(template: String, values...) String // Replace each {} with the next value. {:.2f} rounds a Float.
	HasAnySuffix(s: String, suffixes: List) Bool // Report whether s ends with any of the suffixes.
	HasPrefix(s: String, prefix: String) Bool // Report whether s starts with prefix.
	HasSuffix(s: String, suffix: String) Bool // Report whether s ends with suffix.
	IsBlank(s: String) Bool // Report whether s is empty or only whitespace.
	Join(parts: List, sep: String) String // Join a List of Strings with sep between them.
	Lines(path: String) // Loop over the lines of a UTF-8 file. A read failure stops the program.
	Load(path: String) String // Read a whole UTF-8 file, up to 1 MiB. A failure stops the program.
	Lower(s: String) String // Convert to lowercase.
	NewReplacer(rules: List) // Prepare [search, replacement] pairs. A bad rule stops the program.
	ReadLine() String // Read one line from stdin without its ending. End of input stops the program.
	Repeat(s: String, count: Int) String // Repeat s count times.
	Replace(replacer, s: String) String // Apply a prepared replacer in one pass from left to right.
	Split(s: String, sep: String) List // Split at every separator, keeping empty fields.
	StdinLines() // Loop over the remaining lines of stdin. A read failure stops the program.
	TrimSpace(s: String) String // Remove whitespace from both ends.
	TryCreate(path: String, contents: String) Result // Create a new file, or return err such as already_exists.
	TryLines(path: String) // Loop over the lines of a file as Results. The first err ends the loop.
	TryLoad(path: String) Result // Read a whole file, or return err not_found, io_error or invalid_utf8.
	TryNewReplacer(rules: List) Result // Prepare replacement pairs, or return err invalid_rule.
	WordCounts(lines, mode = "exact") Dict // Count the words in a line stream. Mode "lower" lowercases them.
	Words(s: String) List // Return each run of letters.
math // Convert, round and compare numbers.
	Abs(x) // Return the absolute value as the same type. The smallest Int stops the program.
	CeilToInt(x) Int // Round up. A result outside the Int range stops the program.
	FloorToInt(x) Int // Round down. A result outside the Int range stops the program.
	Max(a, b) // Return the larger of two Ints or two Floats.
	Min(a, b) // Return the smaller of two Ints or two Floats.
	Sqrt(x: Float) Float // Return the square root. A negative Float stops the program.
	ToFloat(n: Int) Float // Convert an Int that Float represents exactly. Others stop the program.
	ToInt(x: Float) Int // Convert a whole Float in the Int range. Others stop the program.
	TruncToInt(x) Int // Round toward zero. A result outside the Int range stops the program.
	TryAbs(x) Result // Return the absolute value, or err out_of_range.
	TryCeilToInt(x) Result // Round up, or return err out_of_range.
	TryFloorToInt(x) Result // Round down, or return err out_of_range.
	TryTruncToInt(x) Result // Round toward zero, or return err out_of_range.
net/http // Fetch JSON over HTTPS.
	TryGetJSON(url: String) Result // Send one GET request and decode the JSON body. It does not follow redirects.
os/cli // Read script arguments and report failure.
	Args() List // Return the arguments after the script path.
	Fail(message: String) // Stop the program with this message and exit status 1.
os/env // Read environment variables.
	Lookup(name: String) Result // Return a granted variable, or err not_found if it is not set.
random // Draw reproducible random numbers. Not for secrets.
	IntN(rng, n: Int) Int // Draw a uniform Int from 0 up to but excluding n.
	New(seed: Int) // Return a generator that repeats the same draws for the same seed.
	SystemSeed() Int // Return an unpredictable seed for New. Not available in tests.
regex // Search text with RE2 regular expressions.
	Compile(pattern: String) // Compile a pattern. A bad pattern stops the program.
	FindFirst(regex, s: String) Dict // Return the first match as a Dict of found, text and groups.
	Match(regex, s: String) Bool // Report whether a compiled pattern matches anywhere in s.
	TryCompile(pattern: String) Result // Compile a pattern, or return err invalid_pattern.
strconv // Convert between numbers and decimal text.
	FormatInt(n: Int) String // Format as decimal digits.
	ParseFloat(s: String) Float // Parse a decimal number. Bad input stops the program.
	ParseInt(s: String) Int // Parse a decimal integer. Bad input stops the program.
	TryParseFloat(s: String) Result // Parse a decimal number, or return err invalid_float or out_of_range.
	TryParseInt(s: String) Result // Parse a decimal integer, or return err invalid_integer or out_of_range.
`
