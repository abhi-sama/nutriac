# Half-open ranges

Use `start..<end` to iterate integer positions from the start up to, but
not including, the end. It runs zero times when the start is at or above
the end. To loop over an existing list without calculating a range, use
`for item := xs` or `for i, item := xs`.

```sh
nutria examples/half_open_ranges/main.nutria
nutria test examples/half_open_ranges/main.nutria
```

Output: `0 red`, `1 green`, `2 blue`, one pair per line. Existing
inclusive ranges such as `0..2` keep their original behavior.
