# Plain-text word frequency

From the repository root:

```sh
go build -o ./nutria ./cmd/nutria
./nutria --allow-read=excerpt.txt examples/text_word_frequency/main.nutria
```

The local fixture is a brief excerpt from Volume I, Book First, Chapter I
of Victor Hugo's [Les Misérables](https://www.gutenberg.org/ebooks/135)
(Project Gutenberg no. 135, translated by Isabel F. Hapgood). The example
is inspired by [Rosetta Code's word-frequency task](https://rosettagit.org/tasks/word-frequency/),
but deliberately does not download or process the full book.

Nutria counts Unicode letter runs, includes attached combining marks,
and splits on digits and punctuation. The program explicitly lowercases
each token. It prints up to ten entries, descending by count and ascending
by word for ties. The file path is relative to the program, not the
terminal's current directory. The file must be UTF-8, bounded to 1 MiB,
and pass the regular runtime budgets too. Lowercasing is not Unicode
normalization or full case folding.
