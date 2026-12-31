package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/nutria-lang/nutriac/compiler"
)

func runDoc(args []string, stdout, stderr io.Writer) int {
	query, format, code, done := parseReport("doc", "[PACKAGE | PACKAGE.NAME | BUILTIN]", docHelp, 0, args, stdout, stderr)
	if done {
		return code
	}
	doc, unknown := compiler.Document(query)
	if unknown != nil {
		writeDiagnostic(stderr, unknown, format, false)
		return 1
	}
	var out strings.Builder
	if format == "json" {
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(doc) // Strings and flags always encode.
	} else if query == "" {
		out.WriteString("Packages:\n")
		for _, pkg := range doc.Packages {
			fmt.Fprintf(&out, "  %-17s %s\n", pkg.Path, pkg.Summary)
		}
		out.WriteString("\nRun nutria doc PACKAGE or nutria doc PACKAGE.NAME for details.\n\nExample program:\n\n" + doc.Example)
	} else {
		writePackageDoc(&out, doc.Packages[0])
	}
	if err := writeCompleteString(stdout, out.String()); err != nil {
		fmt.Fprintln(stderr, "unable to write documentation")
		return 1
	}
	return 0
}

func writePackageDoc(out io.Writer, pkg *compiler.PackageDoc) {
	if pkg.Name != "" {
		fmt.Fprintf(out, "import %s\n", pkg.Path)
	}
	fmt.Fprintf(out, "// %s\n", pkg.Summary)
	for _, export := range pkg.Exports {
		fmt.Fprintf(out, "\n%s\n    %s\n", export.Signature, export.Summary)
		for _, note := range [][2]string{
			{"Effects", strings.Join(export.Effects, ", ")},
			{"Needs", export.Grant},
			{"Example", export.Example},
		} {
			if note[1] != "" {
				fmt.Fprintf(out, "    %s: %s\n", note[0], note[1])
			}
		}
		if !export.CLI {
			fmt.Fprintln(out, "    Only Go hosts can grant this, not the CLI.")
		}
	}
}
