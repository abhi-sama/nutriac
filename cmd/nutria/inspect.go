package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/nutria-lang/nutriac/compiler"
)

// parseReport handles the options shared by commands that print one report.
// It returns done if there is nothing left to run.
func parseReport(name, operand, help string, minArgs int, args []string, stdout, stderr io.Writer) (arg, format string, code int, done bool) {
	p := flag.NewFlagSet(name, flag.ContinueOnError)
	p.SetOutput(io.Discard) // Help text is maintained in help.go.
	p.StringVar(&format, "format", "text", "")
	err := p.Parse(args)
	if err == flag.ErrHelp {
		return "", "", showHelp(stdout, stderr, "auto", help), true
	}
	// An optional operand that is present but empty is likely an unset variable.
	emptyOperand := p.NArg() > minArgs && p.Arg(0) == ""
	if err != nil || emptyOperand || p.NArg() < minArgs || p.NArg() > 1 || (format != "text" && format != "json") {
		usageHint(stderr, "nutria "+name+" [OPTIONS] "+operand, "nutria "+name)
		return "", "", 2, true
	}
	return p.Arg(0), format, 0, false
}

func runInspect(args []string, stdout, stderr io.Writer) int {
	path, format, code, done := parseReport("inspect", "<file.nutria>", inspectHelp, 1, args, stdout, stderr)
	if done {
		return code
	}
	report, checked := compiler.InspectEffects(path)
	if len(checked.Diagnostics) > 0 {
		for _, d := range checked.Diagnostics {
			writeDiagnostic(stderr, d, format, false)
		}
		return 1
	}
	if format == "json" {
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
