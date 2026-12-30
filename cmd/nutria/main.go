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
	if len(args) > 0 && (args[0] == "--version" || args[0] == "-V") {
		if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: nutria --version")
			return 2
		}
		fmt.Fprintln(stdout, "nutria", releaseVersion)
		return 0
	}
	if len(args) == 0 {
		printHelp(stderr, "auto", rootHelp)
		return 2
	}
	if workspaceCLIAvailable && args[0] == "workspace" {
		return runWorkspaceCLI(args[1:], stdin, stdout, stderr)
	}
	switch args[0] {
	case "inspect":
		return runInspect(args[1:], stdout, stderr)
	case "doc":
		return runDoc(args[1:], stdout, stderr)
	case "test":
		return runTestSuite(args[1:], stdout, stderr)
	case "fmt":
		return runFormat(args[1:], stdout, stderr)
	}
	checkCommand := args[0] == "check"
	help, usageText, command := rootHelp, "nutria [OPTIONS] <file.nutria> [ARGS...]", "nutria"
	if checkCommand {
		args = args[1:]
		help, usageText, command = checkHelp, "nutria check [OPTIONS] <file.nutria>", "nutria check"
	}
	parser := flag.NewFlagSet("nutria", flag.ContinueOnError)
	parser.SetOutput(io.Discard) // Help text is maintained in help.go.
	var capabilities, allowNet, allowEnv, allowCreate repeatedStringFlag
	allowRead := repeatedStringFlag{}
	parser.Var(&capabilities, "capabilities", "")
	parser.Var(&capabilities, "caps", "")
	parser.Var(&allowNet, "allow-net", "")
	allowClock := parser.Bool("allow-clock", false, "")
	parser.Var(&allowEnv, "allow-env", "")
	parser.Var(&allowRead, "allow-read", "")
	parser.Var(&allowCreate, "allow-create", "")
	var maxSteps int
	parser.Func("max-steps", "", func(value string) error {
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
	// The root invocation retains the compatibility flag and internal fixture
	// mode. The check command cannot disable checking or start a fixture.
	check, testFixture := checkCommand, false
	if !checkCommand {
		parser.BoolVar(&testFixture, "test-fixture", false, "")
		parser.BoolVar(&check, "check", false, "")
	}
	tests := parser.Bool("tests", false, "")
	vm := parser.Bool("experimental-vm", false, "")
	// Compatibility alias for earlier experimental invocations. Fusion is now
	// always enabled when --experimental-vm is selected.
	vmFusion := parser.Bool("experimental-vm-fusion", false, "")
	repl := parser.Bool("repl", false, "")
	format := parser.String("diagnostic-format", "text", "")
	color := parser.String("color", "auto", "")
	usage := func(out io.Writer) {
		usageHint(out, usageText, command)
	}
	if err := parser.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return showHelp(stdout, stderr, *color, help)
		}
		fmt.Fprintln(stderr, safeText(err.Error(), 240))
		usage(stderr)
		return 2
	}
	if (*vm || *vmFusion) && !compiler.ExperimentalVMAvailable {
		fmt.Fprintln(stderr, "experimental VM is not included; build with -tags nutria_experimental_vm")
		return 2
	}
	clockFlag := false
	parser.Visit(func(f *flag.Flag) { clockFlag = clockFlag || f.Name == "allow-clock" })
	failCapabilities := func(path, message string) int {
		writeDiagnostic(stderr, &token.Diagnostic{
			At: token.Pos{File: path}, Code: token.InvalidCapabilities, Message: message,
		}, *format, useColor(stderr, *color))
		return 2
	}
	var policyPath string
	if len(capabilities) != 0 {
		if len(capabilities) != 1 || capabilities[0] == "" {
			return failCapabilities("", "specify --capabilities exactly once with a file path")
		}
		if len(allowNet)+len(allowEnv)+len(allowRead)+len(allowCreate) != 0 || clockFlag {
			return failCapabilities("", "--capabilities cannot be combined with --allow-net, --allow-env, --allow-read, --allow-create or --allow-clock")
		}
		if *repl || testFixture || parser.NArg() == 0 || (check && parser.NArg() != 1) {
			return failCapabilities("", "--capabilities requires a native script entry (run or --check)")
		}
		if (*format != "text" && *format != "json") || (*color != "auto" && *color != "always" && *color != "never") {
			usage(stderr)
			return 2
		}
		policyPath = capabilities[0]
		policy, err := loadCapabilities(policyPath)
		if err != nil {
			return failCapabilities(policyPath, err.Error())
		}
		if check {
			if d := compiler.CheckReadGrantDirectories(parser.Arg(0), policy.read); d != nil {
				return failCapabilities(policyPath, d.Message)
			}
		} else {
			allowRead = append(allowRead, policy.read...)
			allowCreate = policy.create
			// The current network runtime only dispatches HTTPS GET.
			// A future method must not interpret AllowNet as its grant.
			allowEnv, allowNet = policy.env, policy.httpsGet
			*allowClock = policy.clock
		}
	} else if len(allowRead) != 0 {
		if check || *repl {
			fmt.Fprintln(stderr, "--allow-read is only available for native script runs")
			return 2
		}
		if err := compiler.ValidateReadGrants(allowRead); err != nil {
			fmt.Fprintln(stderr, safeText(err.Error(), 240))
			return 2
		}
	}
	if len(capabilities) == 0 && len(allowCreate) != 0 {
		if check || *repl || testFixture {
			fmt.Fprintln(stderr, "--allow-create is only available for native script runs")
			return 2
		}
		if err := compiler.ValidateCreateGrants(allowCreate); err != nil {
			fmt.Fprintln(stderr, safeText(err.Error(), 240))
			return 2
		}
	}
	if len(capabilities) == 0 && len(allowEnv) != 0 {
		if check || *repl || testFixture {
			fmt.Fprintln(stderr, "--allow-env is only available for native script runs")
			return 2
		}
		if err := compiler.ValidateEnvGrants(allowEnv); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	if clockFlag && (check || *repl || testFixture) {
		fmt.Fprintln(stderr, "--allow-clock is only available for native script runs")
		return 2
	}
	if maxSteps != 0 && (check || *repl || testFixture) {
		fmt.Fprintln(stderr, "--max-steps is only available for native script runs")
		return 2
	}
	if (*repl && (parser.NArg() != 0 || check)) || (!*repl && parser.NArg() == 0) ||
		(check && parser.NArg() != 1) ||
		((check || *repl) && len(allowNet) != 0) ||
		(*format != "text" && *format != "json") ||
		(*color != "auto" && *color != "always" && *color != "never") {
		usage(stderr)
		return 2
	}
	if *tests && !check {
		fmt.Fprintln(stderr, "--tests requires --check")
		return 2
	}
	if *vmFusion && !*vm {
		fmt.Fprintln(stderr, "--experimental-vm-fusion requires --experimental-vm")
		return 2
	}
	if *vm && (*repl || check || testFixture) {
		fmt.Fprintln(stderr, "--experimental-vm requires a native script run")
		return 2
	}
	if *repl {
		return runREPL(stdin, stdout, stderr, *format, *color)
	}
	if check {
		diagnostics := compiler.CheckWithOptions(parser.Arg(0), nil, compiler.CheckOptions{Tests: *tests}).Diagnostics
		for _, diagnostic := range diagnostics {
			writeDiagnostic(stderr, diagnostic, *format, useColor(stderr, *color))
		}
		failed := len(diagnostics) != 0
		if *tests {
			for _, err := range checkTestSetup(parser.Arg(0), len(diagnostics), prepareTestSuite) {
				writeDiagnostic(stderr, err, *format, useColor(stderr, *color))
				failed = true
			}
		}
		if failed {
			return 1
		}
		return 0
	}
	err := compiler.RunWithOptions(parser.Arg(0), stdout, compiler.RunOptions{
		Args: parser.Args()[1:], Input: stdin, AllowNet: allowNet, AllowEnv: allowEnv, AllowClock: *allowClock, AllowRead: allowRead, AllowCreate: allowCreate, IncludeSource: *format == "text", TestFixture: testFixture, MaxSteps: maxSteps, ExperimentalBytecode: *vm, ExperimentalBytecodeFusion: *vmFusion,
	})
	if err == nil {
		return 0
	}
	if d, ok := err.(*token.Diagnostic); ok && d.Code == token.InvalidCapabilities {
		return failCapabilities(policyPath, d.Message)
	}
	if !testFixture {
		err = withCLIRunHint(err, len(capabilities) != 0, maxSteps)
	}
	writeDiagnostic(stderr, err, *format, useColor(stderr, *color))
	return 1
}

// Each occurrence appends a single argument. The CLI owns its help text,
// so the default displayed by flag.Value is intentionally empty.
type repeatedStringFlag []string

func (r *repeatedStringFlag) String() string { return "" }
func (r *repeatedStringFlag) Set(value string) error {
	*r = append(*r, value)
	return nil
}
