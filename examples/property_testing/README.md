# Check every valid page size

```sh
nutria examples/property_testing/main.nutria
nutria test examples/property_testing/main.nutria
```

Running prints `100`. Testing checks every size from 2 through 100, then
checks the bounds against the seeded Int cases. To see a counterexample,
change the first comparison to `n < 4`, then rerun Test. The exhaustive
case reports `3`; the seeded bounds test still passes.
