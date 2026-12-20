package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/nutria-lang/nutriac/compiler"
	"github.com/nutria-lang/nutriac/internal/lsp"
	"github.com/nutria-lang/nutriac/token"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--lsp" {
		if err := lsp.Serve(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(runCLIWithInput(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	return runCLIWithInput(args, os.Stdin, stdout, stderr)
}

func runCLIWithInput(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "test" {
		return runTestSuite(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "fmt" {
		return runFormat(args[1:], stdout, stderr)
	}
	parser := flag.NewFlagSet("nutria", flag.ContinueOnError)
	parser.SetOutput(io.Discard)
	var capabilities []string
	parser.Func("capabilities", "load strict JSON grants for a native script", func(value string) error {
		capabilities = append(capabilities, value)
		return nil
	})
	var allowNet []string
	parser.Func("allow-net", "allow an exact HTTPS host or all public hosts", func(value string) error {
		allowNet = append(allowNet, value)
		return nil
	})
	var allowEnv []string
	parser.Func("allow-env", "allow an exact environment variable name (repeatable)", func(value string) error {
		allowEnv = append(allowEnv, value)
		return nil
	})
	allowRead := []string{}
	parser.Func("allow-read", "allow one script-relative data file (repeatable)", func(value string) error {
		allowRead = append(allowRead, value)
		return nil
	})
	var maxSteps int
	parser.Func("max-steps", "set a native script's execution step limit", func(value string) error {
		if maxSteps != 0 {
			return fmt.Errorf("specify --max-steps only once")
		}
		for _, c := range value {
			if c < '0' || c > '9' {
				return fmt.Errorf("--max-steps must be a decimal integer from 1 to %d", compiler.MaxRunSteps)
			}
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > compiler.MaxRunSteps {
			return fmt.Errorf("--max-steps must be a decimal integer from 1 to %d", compiler.MaxRunSteps)
		}
		maxSteps = n
		return nil
	})
	// The test runner starts fatal fixtures in script mode with entropy disabled.
	testFixture := parser.Bool("test-fixture", false, "run a subprocess test fixture")
	check := parser.Bool("check", false, "check source without running it")
	vm := parser.Bool("experimental-vm", false, "run eligible functions through the local bytecode experiment")
	vmFusion := parser.Bool("experimental-vm-fusion", false, "also test fused VM metering")
	repl := parser.Bool("repl", false, "start a one-line interactive session")
	format := parser.String("diagnostic-format", "text", "text or json")
	color := parser.String("color", "auto", "auto, always, or never")
	usage := func(out io.Writer) {
		fmt.Fprintln(out, "usage: nutria [--check] [--capabilities=FILE | --allow-net=host|all --allow-env=NAME --allow-read=PATH] [--max-steps=N] [--diagnostic-format=text|json] [--color=auto|always|never] <file.nutria> [arg ...]")
		fmt.Fprintln(out, "       nutria test [--diagnostic-format=text|json] [--match name] <file.nutria>")
		fmt.Fprintln(out, "       nutria fmt [--write] <file.nutria>")
		fmt.Fprintln(out, "       nutria --repl  # interactive session")
		fmt.Fprintln(out, "       nutria --lsp  # diagnostics server over stdio")
		if compiler.ExperimentalVMAvailable {
			fmt.Fprintln(out, "       nutria --experimental-vm [--experimental-vm-fusion] <file.nutria>")
		}
	}
	if err := parser.Parse(args); err != nil {
		if err == flag.ErrHelp {
			usage(stdout)
			return 0
		}
		fmt.Fprintln(stderr, safeText(err.Error(), 240))
		usage(stderr)
		return 2
	}
	if (*vm || *vmFusion) && !compiler.ExperimentalVMAvailable {
		fmt.Fprintln(stderr, "experimental VM is not included; build with -tags nutria_experimental_vm")
		return 2
	}
	if len(capabilities) != 0 {
		fail := func(path, message string) int {
			writeDiagnostic(stderr, &token.Diagnostic{
				At: token.Pos{File: path}, Code: token.InvalidCapabilities, Message: message,
			}, *format, useColor(stderr, *color))
			return 2
		}
		if len(capabilities) != 1 || capabilities[0] == "" {
			return fail("", "specify --capabilities exactly once with a file path")
		}
		if len(allowNet)+len(allowEnv)+len(allowRead) != 0 {
			return fail("", "--capabilities cannot be combined with --allow-net, --allow-env or --allow-read")
		}
		if *repl || *testFixture || parser.NArg() == 0 || (*check && parser.NArg() != 1) {
			return fail("", "--capabilities requires a native script entry (run or --check)")
		}
		if (*format != "text" && *format != "json") || (*color != "auto" && *color != "always" && *color != "never") {
			usage(stderr)
			return 2
		}
		path := capabilities[0]
		policy, err := loadCapabilities(path)
		if err != nil {
			return fail(path, err.Error())
		}
		if !*check {
			allowRead = append(allowRead, policy.read...)
			// The current network runtime only dispatches HTTPS GET.
			// A future method must not interpret AllowNet as its grant.
			allowEnv, allowNet = policy.env, policy.httpsGet
		}
	} else if len(allowRead) != 0 {
		if *check || *repl {
			fmt.Fprintln(stderr, "--allow-read is only available for native script runs")
			return 2
		}
		if err := compiler.ValidateReadGrants(allowRead); err != nil {
			fmt.Fprintln(stderr, safeText(err.Error(), 240))
			return 2
		}
	}
	if len(capabilities) == 0 && len(allowEnv) != 0 {
		if *check || *repl || *testFixture {
			fmt.Fprintln(stderr, "--allow-env is only available for native script runs")
			return 2
		}
		if err := compiler.ValidateEnvGrants(allowEnv); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	if maxSteps != 0 && (*check || *repl || *testFixture) {
		fmt.Fprintln(stderr, "--max-steps is only available for native script runs")
		return 2
	}
	if (*repl && (parser.NArg() != 0 || *check)) || (!*repl && parser.NArg() == 0) ||
		(*check && parser.NArg() != 1) ||
		((*check || *repl) && len(allowNet) != 0) ||
		(*format != "text" && *format != "json") ||
		(*color != "auto" && *color != "always" && *color != "never") {
		usage(stderr)
		return 2
	}
	if *vmFusion && !*vm {
		fmt.Fprintln(stderr, "--experimental-vm-fusion requires --experimental-vm")
		return 2
	}
	if *vm && (*repl || *check || *testFixture) {
		fmt.Fprintln(stderr, "--experimental-vm requires a native script run")
		return 2
	}
	if *repl {
		return runREPL(stdin, stdout, stderr, *format, *color)
	}
	if *check {
		diagnostics := compiler.Check(parser.Arg(0), nil).Diagnostics
		for _, diagnostic := range diagnostics {
			writeDiagnostic(stderr, diagnostic, *format, useColor(stderr, *color))
		}
		if len(diagnostics) != 0 {
			return 1
		}
		return 0
	}
	err := compiler.RunWithOptions(parser.Arg(0), stdout, compiler.RunOptions{
		Args: parser.Args()[1:], Input: stdin, AllowNet: allowNet, AllowEnv: allowEnv, AllowRead: allowRead, IncludeSource: *format == "text", TestFixture: *testFixture, MaxSteps: maxSteps, ExperimentalBytecode: *vm, ExperimentalBytecodeFusion: *vmFusion,
	})
	if err == nil {
		return 0
	}
	if !*testFixture {
		err = withCLIMissingGrantHint(err, len(capabilities) != 0)
	}
	writeDiagnostic(stderr, err, *format, useColor(stderr, *color))
	return 1
}
