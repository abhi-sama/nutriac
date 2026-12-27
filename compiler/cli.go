package compiler

import (
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

const (
	maxScriptArgs     = 1024
	maxScriptArgBytes = 64 << 10
)

func checkScriptArgs(args []string) error {
	if len(args) > maxScriptArgs {
		return &token.Diagnostic{Message: "too many script arguments (limit 1024)"}
	}
	remaining := maxScriptArgBytes
	for _, arg := range args {
		if len(arg) > remaining {
			return &token.Diagnostic{Message: "script arguments exceed the combined 64 KiB size limit"}
		}
		if !utf8.ValidString(arg) {
			return &token.Diagnostic{Message: "script arguments must be valid UTF-8"}
		}
		remaining -= len(arg)
	}
	return nil
}

func cliModule() *module {
	return &module{name: "cli", native: map[string]builtin{
		"Args": func(m *machine, at token.Pos, args []any) any {
			if len(args) != 0 {
				m.fail(at, "cli.Args takes no arguments")
			}
			m.charge(at, len(m.scriptArgs))
			values := make([]any, len(m.scriptArgs))
			for i, value := range m.scriptArgs {
				values[i] = value
			}
			return &list{boxed: values}
		},
		"Fail": func(m *machine, at token.Pos, args []any) any {
			if len(args) != 1 {
				m.fail(at, "cli.Fail expects one message string")
			}
			message, ok := args[0].(string)
			if !ok {
				m.fail(at, "cli.Fail expects one message string")
			}
			panic(&token.Diagnostic{At: at, Code: token.ProgramFailure, Message: message})
		},
	}}
}
