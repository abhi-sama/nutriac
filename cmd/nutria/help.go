package main

import (
	"fmt"
	"io"
	"strings"
)

// releaseVersion is set by the release builder. Ordinary go builds are
// deliberately labeled devel rather than claiming a release tag.
var releaseVersion = "devel"

const rootHelp = `Nutria - a programming language for predictable programs

Usage:
  nutria [OPTIONS] <file.nutria> [ARGS...]
  nutria <COMMAND> [OPTIONS]

Commands:
  check                    Check source without executing
  test                     Run tests and properties
  fmt                      Format source files or directory trees
  inspect                  Analyze program effects without executing
  doc                      Look up standard packages and functions
` + workspaceHelpLine + `
Options:
  --check                  Legacy alias for check; except test bodies
  --tests                  Include test bodies in check or --check
  --max-steps=N            Set a native script's execution step limit
  --diagnostic-format=FMT  Diagnostic output: text (default), json
  --color=WHEN             Color: auto (default), always, never
  --repl                   Start an interactive session
  --lsp                    Start the language server over stdio
  -V, --version            Print version information
  -h, --help               Show this help

Capabilities:
  --capabilities=FILE      Load a strict JSON capability policy
  --caps=FILE              Alias for --capabilities
  --allow-read=PATH        Grant one exact script-relative file (repeatable)
  --allow-create=PATH      Grant creation of one exact new file (repeatable)
  --allow-net=HOST|all     Grant HTTPS GET to an exact host or all public hosts
  --allow-env=NAME         Grant an environment read (repeatable)
  --allow-clock            Grant wall-clock reads

Use a policy file or individual grants, not both.
Only options before the script filename are handled by Nutria.
Run nutria <command> --help for command-specific options.
`

const checkHelp = `Check source without executing

Usage:
  nutria check [OPTIONS] <file.nutria>

Options:
  --tests                  Include test bodies
  --capabilities=FILE      Load a strict JSON capability policy
  --caps=FILE              Alias for --capabilities
  --diagnostic-format=FMT  Diagnostic output: text (default), json
  --color=WHEN             Color: auto (default), always, never
  -h, --help               Show this help

Legacy: nutria --check [OPTIONS] <file.nutria>
`

const testHelp = `Run tests and properties

Usage:
  nutria test [OPTIONS] <file.nutria>

Options:
  --match NAME             Run a test by exact name
  --seed N                 Set the unsigned 64-bit property seed
  --replay VALUES          Replay exact comma-separated property inputs
                           (requires --match)
  --diagnostic-format=FMT  Output: text (default), json
  -h, --help               Show this help
`

const fmtHelp = `Format Nutria source without changing its behavior

Usage:
  nutria fmt [OPTIONS] <file.nutria>
  nutria fmt --recursive [OPTIONS] <directory>

Options:
  --write                  Apply formatting; otherwise preview changes
  --recursive              Visit .nutria files throughout a directory tree
  --diagnostic-format=FMT  Diagnostic output: text (default), json
  --color=WHEN             Color: auto (default), always, never
  -h, --help               Show this help

Recursive preview lists changed paths; --write applies the changes.
`

const inspectHelp = `Inspect possible program effects without executing

Usage:
  nutria inspect [OPTIONS] <file.nutria>

Options:
  --format=FMT             Output: text (default), json
  -h, --help               Show this help
`

const docHelp = `Look up standard packages and functions

Usage:
  nutria doc [OPTIONS] [PACKAGE | PACKAGE.NAME | BUILTIN]

Examples:
  nutria doc               List the packages and show an example program
  nutria doc io/text       Show every function in a package
  nutria doc text.Split    Show one function
  nutria doc Println       Show a function that needs no import

Options:
  --format=FMT             Output: text (default), json
  -h, --help               Show this help
`

// Color only help headings and option/command labels. The same fixed-width
// plain text is used in pipelines and tests; ANSI codes never affect alignment.
func printHelp(out io.Writer, mode, help string) error {
	if !useColor(out, mode) {
		return writeCompleteString(out, help)
	}
	for help != "" {
		var line string
		line, help, _ = strings.Cut(help, "\n")
		if len(line) > 0 && line[0] != ' ' && line[len(line)-1] == ':' {
			line = "\x1b[1;32m" + line + "\x1b[0m"
		} else if len(line) > 2 && line[:2] == "  " && line[2] != ' ' {
			if i := strings.Index(line[2:], "  "); i >= 0 {
				i += 2
				line = "  \x1b[1;36m" + line[2:i] + "\x1b[0m" + line[i:]
			}
		}
		if err := writeCompleteString(out, line+"\n"); err != nil {
			return err
		}
	}
	return nil
}

func writeCompleteString(out io.Writer, s string) error {
	n, err := io.WriteString(out, s)
	if err == nil && n != len(s) {
		return io.ErrShortWrite
	}
	return err
}

func showHelp(stdout, stderr io.Writer, mode, help string) int {
	if err := printHelp(stdout, mode, help); err != nil {
		fmt.Fprintln(stderr, "unable to write help")
		return 1
	}
	return 0
}

func usageHint(out io.Writer, usage, command string) {
	io.WriteString(out, "usage: "+usage+"\nRun "+command+" --help for details.\n")
}
