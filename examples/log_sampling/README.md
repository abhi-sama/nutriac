# Sample a log reproducibly

```sh
nutria --allow-read=sample.txt examples/log_sampling/main.nutria
nutria --allow-read=sample.txt examples/log_sampling/main.nutria sample.txt 7
nutria test examples/log_sampling/main.nutria
```

Each line has a 1-in-5 chance of being printed. This is not a fixed-size
sample: a short log can produce no output. The same seed and input order
select the same lines, in their original order. The defaults are the
bundled log and seed 42, which selects these five lines:

```text
INFO request GET /items 200
WARN cache miss item=24
INFO request POST /items 201
WARN request GET /items/99 404
INFO queue job=102 finished
```

The script reads one line at a time and prints picks immediately. To sample
your own log, put it beside the script, grant its exact relative path with
`--allow-read`, and pass that path as an argument. Nutria's
line-length and execution limits still apply.


From a native shell, use `-` as this script's argument to sample stdin:

```sh
cat examples/log_sampling/sample.txt | nutria examples/log_sampling/main.nutria - 42
```

The same seed and lines yield the same output. The playground still uses
the bundled file.
