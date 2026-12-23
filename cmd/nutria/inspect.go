package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/nutria-lang/nutriac/compiler"
)

func runInspect(args []string, stdout, stderr io.Writer) int {
	usage := func(out io.Writer) {
		usageHint(out, "nutria inspect [OPTIONS] <file.nutria>", "nutria inspect")
	}
	p := flag.NewFlagSet("inspect", flag.ContinueOnError)
	p.SetOutput(io.Discard) // Help text is maintained in help.go.
	format := p.String("format", "text", "")
	if err := p.Parse(args); err != nil {
		if err == flag.ErrHelp {
			printHelp(stdout, "auto", inspectHelp)
			return 0
		}
		usage(stderr)
		return 2
	}
	if p.NArg() != 1 || (*format != "text" && *format != "json") {
		usage(stderr)
		return 2
	}
	report, checked := compiler.InspectEffects(p.Arg(0))
	if len(checked.Diagnostics) > 0 {
		for _, d := range checked.Diagnostics {
			writeDiagnostic(stderr, d, *format, false)
		}
		return 1
	}
	if *format == "json" {
		enc := json.NewEncoder(stdout)
		if err := enc.Encode(report); err != nil {
			fmt.Fprintln(stderr, "unable to write effect report")
			return 1
		}
		return 0
	}
	printSummary := func(s compiler.EffectSummary) {
		labels := append([]string{}, s.Effects...)
		if s.Unknown {
			labels = append(labels, "unknown")
		}
		if s.Pure {
			labels = append(labels, "pure")
		}
		if s.MayFail {
			labels = append(labels, "may_fail")
		}
		fmt.Fprintf(stdout, "%s.%s (%s:%d)  %s\n", s.Package, s.Name, safeText(s.File, 240), s.Line, strings.Join(labels, ", "))
	}
	fmt.Fprintln(stdout, "Entry point (transitive effects):")
	printSummary(report.Entry)
	fmt.Fprintln(stdout, "\nFunctions and methods:")
	for _, s := range report.Functions {
		printSummary(s)
	}
	return 0
}
