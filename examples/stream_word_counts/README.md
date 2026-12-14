# Streaming word counts

From the repository root:

```sh
go build -o ./nutria ./cmd/nutria
./nutria --allow-read=sample.txt examples/stream_word_counts/main.nutria
```

The script prints `{"café":2,"tea":3}`. It reads one line at a time and
stores only the distinct words and their counts. To try another file,
copy the script into a directory with your UTF-8 file named `sample.txt`.
The optional `"lower"` mode applies the same simple Unicode lowercasing
as `text.Lower`; omit it to preserve case.
