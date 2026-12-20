# Exact elapsed time

Run `nutria examples/datetime_elapsed/main.nutria` from the repository root.
It prints `0 250000000`: the explicit evaluation instant is one quarter
of a second after the expiry. No clock access is needed.

Run `nutria test examples/datetime_elapsed/main.nutria` to verify the
reversed interval has the opposite sign.
