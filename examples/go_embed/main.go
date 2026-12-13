// This example reads exactly the source and excerpt selected by the Go host.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"path/filepath"
	"testing/fstest"

	nutria "github.com/nutria-lang/nutriac"
)

func main() {
	dir := flag.String("fixture", "examples/text_word_frequency", "word-frequency example directory")
	flag.Parse()
	source, err := os.ReadFile(filepath.Join(*dir, "main.nutria"))
	if err != nil {
		log.Fatal(err)
	}
	excerpt, err := os.ReadFile(filepath.Join(*dir, "excerpt.txt"))
	if err != nil {
		log.Fatal(err)
	}
	if err := nutria.Run(context.Background(), nutria.RunOptions{
		Source: string(source),
		Args:   flag.Args(),
		Stdout: os.Stdout,
		ReadFS: fstest.MapFS{"excerpt.txt": {Data: excerpt}},
	}); err != nil {
		log.Fatal(err)
	}
}
