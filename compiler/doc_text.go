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
	Len(value) Int // Count the code points in a String or the entries in a List, Dict or Set. | 11/3025/3031/slde
	Print(values...) // Write values to stdout with no separators or final newline. | 0*/0/0/?
	Println(values...) // Write values to stdout, separated by spaces and ending with a newline. | 0*/0/0/?
collections/dict // Read dictionary entries with a fallback.
	Get(d: Dict, key, fallback) // Return the value for key, or fallback if the key is absent. | 33/0/0/d,sib,?
collections/list // Change, copy, sort and transform lists.
	Append(xs: List, item) // Add item to the end of xs in place. | 22/0/0/l,?
	Filter(xs: List, keep) List // Return the items for which keep(item) returns true. | 22/3025/0/l,u
	Map(xs: List, f) List // Return the result of f(item) for each item, in order. | 22/3025/0/l,u
	ParallelFilter(xs: List, keep) List // Filter with parallel workers. The callback must be provably pure. | 22/3025/0/l,u
	ParallelMap(xs: List, f) List // Map with parallel workers. The callback must be provably pure. | 22/3025/0/l,u
	Pop(xs: List) // Remove and return the last item. An empty list stops the program. | 11/0/0/l
	Reverse(xs: List) List // Return a shallow copy in reverse order. | 11/0/0/l
	Slice(xs: List, start: Int, end: Int) List // Return a shallow copy from start up to but excluding end. | 33/0/0/l,i,i
	Sorted(xs: List, before) List // Return a stable sorted copy. before(a, b) returns true if a goes first. | 22/0/0/l,u
	TryPop(xs: List) Result // Remove and return the last item, or err empty_list. | 11/0/0/l
collections/set // Build and query sets.
	Add(s: Set, member) Bool // Add member in place. Return false if it was already present. | 22/0/0/e,sib
	Contains(s: Set, member) Bool // Report whether member is in s. | 22/0/0/e,sib
	FromList(xs: List) Set // Return a set of the items in first-seen order. | 11/0/0/l
	New() Set // Return an empty set. | 00/0/0/
core/result // Construct and inspect Results.
	Code(result) String // Return the error code. A successful Result stops the program. | 11/0/0/r
	Error(result) String // Return the error message. A successful Result stops the program. | 11/0/0/r
	Failure(code: String, message: String) Result // Construct a failed Result with a 1–64 character snake_case code. | 22/3025/3031/s,s
	Ok(result) Bool // Report whether the Result is a success. | 11/0/0/r
	Success(value) Result // Construct a successful Result containing a storable value, including null. | 11/3025/0/?
	Value(result) // Return the success value. A failed Result stops the program. | 11/0/0/r
core/test // Make assertions. Only available while nutria test runs.
	Equal(got, want) // Fail unless two scalars have the same type and value. | 22/5001/5001/nbsif,nbsif
	ExpectError(result, code: String) // Fail unless the Result is an err with this code. | 22/5001/5001/r,s
datetime // Parse, format and compare timestamps.
	Between(start: datetime.Timestamp, end: datetime.Timestamp) // Return the exact signed duration from start to end. | 22/3032/3032/T,T
	Compare(a: datetime.Timestamp, b: datetime.Timestamp) Int // Return -1, 0 or 1 if a is before, equal to or after b. | 22/3032/3032/T,T
	DurationParts(duration) Tuple // Return the whole seconds and remaining nanoseconds. | 11/3032/3032/D
	Format(t: datetime.Timestamp) String // Format with the original offset and time zone. | 11/3032/3032/T
	FormatUTC(t: datetime.Timestamp) String // Format in UTC. | 11/3032/3032/T
	Now() datetime.Timestamp // Return the current time in UTC. | 00/3032/0/
	Parse(s: String) datetime.Timestamp // Parse RFC 3339 with an optional [Zone]. Bad input stops the program. | 11/3032/3032/s
	Timestamp // An instant with its offset and optional time zone, for use in contracts.
	TryParse(s: String) Result // Parse like Parse, but return err for bad input. | 11/3032/3032/s
enc/json // Decode and encode JSON.
	Dumps(value) String // Encode a value as JSON with sorted object keys. | 11/0/0/?
	Load(path: String) // Decode a JSON file. A failure stops the program. | 11/0/0/s
	Loads(s: String) // Decode a JSON String. A failure stops the program. | 11/0/0/s
	TryLoad(path: String) Result // Decode a JSON file, or return err not_found, io_error or invalid_json. | 11/0/0/s
	TryStdinItems(path: String) // Loop over stdin JSON items as Results. A path looks like "runs[].results[]". | 11/0/0/s
glob // Match paths against glob patterns without reading files.
	Compile(pattern: String) // Compile a pattern of *, ?, [a-z] and **. A bad pattern stops the program. | 11/3016/3016/s
	Match(glob, path: String) Bool // Report whether a compiled glob matches the whole path. | 22/3016/3016/G,s
	TryCompile(pattern: String) Result // Compile a pattern, or return err invalid_pattern. | 11/3016/3016/s
io/text // Read, search, split and format text.
	Contains(s: String, part: String) Bool // Report whether part occurs in s. | 22/3014/3014/s,s
	Format(template: String, values...) String // Replace each {} with the next value. {:.2f} rounds a Float. | 1*/3018/3018/s,?
	HasAnySuffix(s: String, suffixes: List) Bool // Report whether s ends with any of the suffixes. | 22/3014/3014/s,l
	HasPrefix(s: String, prefix: String) Bool // Report whether s starts with prefix. | 22/3014/3014/s,s
	HasSuffix(s: String, suffix: String) Bool // Report whether s ends with suffix. | 22/3014/3014/s,s
	IsBlank(s: String) Bool // Report whether s is empty or only whitespace. | 11/3014/3014/s
	Join(parts: List, sep: String) String // Join a List of Strings with sep between them. | 22/3012/3012/l,s
	Lines(path: String) // Loop over the lines of a UTF-8 file. A read failure stops the program. | 11/0/0/s
	Load(path: String) String // Read a whole UTF-8 file, up to 1 MiB. A failure stops the program. | 11/0/0/s
	Lower(s: String) String // Convert to lowercase. | 11/0/0/s
	NewReplacer(rules: List) // Prepare [search, replacement] pairs. A bad rule stops the program. | 11/3017/3017/l
	ReadLine() String // Read one line from stdin without its ending. End of input stops the program. | 00/3013/0/
	Repeat(s: String, count: Int) String // Repeat s count times. | 22/3007/3007/s,i
	Replace(replacer, s: String) String // Apply a prepared replacer in one pass from left to right. | 22/3017/3017/X,s
	Split(s: String, sep: String) List // Split at every separator, keeping empty fields. | 22/3010/3010/s,s
	StdinLines() // Loop over the remaining lines of stdin. A read failure stops the program. | 00/3013/0/
	TrimSpace(s: String) String // Remove whitespace from both ends. | 11/3011/3011/s
	TryCreate(path: String, contents: String) Result // Create a new file, or return err such as already_exists. | 22/0/0/s,s
	TryLines(path: String) // Loop over the lines of a file as Results. The first err ends the loop. | 11/0/0/s
	TryLoad(path: String) Result // Read a whole file, or return err not_found, io_error or invalid_utf8. | 11/0/0/s
	TryNewReplacer(rules: List) Result // Prepare replacement pairs, or return err invalid_rule. | 11/3017/3017/l
	WordCounts(lines, mode = "exact") Dict // Count the words in a line stream. Mode "lower" lowercases them. | 12/0/0/L,s
	Words(s: String) List // Return each run of letters. | 11/0/0/s
	CodePoint(ch: String) Int // Return the scalar value of a one-code-point String. | 11/3025/3038/s
	FromCodePoint(n: Int) String // Encode one Unicode scalar value as a String. | 11/3025/3038/i
	TryCodePoint(ch: String) Result // Return the scalar value, or err invalid_code_point_count. | 11/3025/3038/s
	TryFromCodePoint(n: Int) Result // Encode the scalar, or return err invalid_code_point. | 11/3025/3038/i
math // Convert, round and compare numbers.
	Abs(x) // Return the absolute value as the same type. The smallest Int stops the program. | 11/3003/3003/if
	CeilToInt(x) Int // Round up. A result outside the Int range stops the program. | 11/3003/3003/if
	FloorToInt(x) Int // Round down. A result outside the Int range stops the program. | 11/3003/3003/if
	Max(a, b) // Return the larger of two Ints or two Floats. | 22/3003/3003/i,i;f,f
	Min(a, b) // Return the smaller of two Ints or two Floats. | 22/3003/3003/i,i;f,f
	Sqrt(x: Float) Float // Return the square root. A negative Float stops the program. | 11/3003/3003/f
	ToFloat(n: Int) Float // Convert an Int that Float represents exactly. Others stop the program. | 11/3003/3003/i
	ToInt(x: Float) Int // Convert a whole Float in the Int range. Others stop the program. | 11/3003/3003/f
	TruncToInt(x) Int // Round toward zero. A result outside the Int range stops the program. | 11/3003/3003/if
	TryAbs(x) Result // Return the absolute value, or err out_of_range. | 11/3003/3003/if
	TryCeilToInt(x) Result // Round up, or return err out_of_range. | 11/3003/3003/if
	TryFloorToInt(x) Result // Round down, or return err out_of_range. | 11/3003/3003/if
	TryTruncToInt(x) Result // Round toward zero, or return err out_of_range. | 11/3003/3003/if
net/http // Fetch JSON over HTTPS.
	TryGetJSON(url: String) Result // Send one GET request and decode the JSON body. It does not follow redirects. | 11/0/0/s
os/cli // Read script arguments and report failure.
	Args() List // Return the arguments after the script path. | 00/0/0/
	Fail(message: String) // Stop the program with this message and exit status 1. | 11/0/0/s
os/env // Read environment variables.
	Lookup(name: String) Result // Return a granted variable, or err not_found if it is not set. | 11/3015/3015/s
random // Draw reproducible random numbers. Not for secrets.
	IntN(rng, n: Int) Int // Draw a uniform Int from 0 up to but excluding n. | 22/3008/3008/R,i
	New(seed: Int) // Return a generator that repeats the same draws for the same seed. | 11/3008/3008/i
	SystemSeed() Int // Return an unpredictable seed for New. Not available in tests. | 00/3008/0/
regex // Search text with RE2 regular expressions.
	Compile(pattern: String) // Compile a pattern. A bad pattern stops the program. | 11/3009/3009/s
	FindFirst(regex, s: String) Dict // Return the first match as a Dict of found, text and groups. | 22/3009/3009/Q,s
	Match(regex, s: String) Bool // Report whether a compiled pattern matches anywhere in s. | 22/3009/3009/Q,s
	TryCompile(pattern: String) Result // Compile a pattern, or return err invalid_pattern. | 11/3009/3009/s
strconv // Convert between numbers and decimal text.
	FormatInt(n: Int) String // Format as decimal digits. | 11/3003/3003/i
	ParseFloat(s: String) Float // Parse a decimal number. Bad input stops the program. | 11/3003/3003/s
	ParseInt(s: String) Int // Parse a decimal integer. Bad input stops the program. | 11/3003/3003/s
	TryParseFloat(s: String) Result // Parse a decimal number, or return err invalid_float or out_of_range. | 11/3003/3003/s
	TryParseInt(s: String) Result // Parse a decimal integer, or return err invalid_integer or out_of_range. | 11/3003/3003/s
`
