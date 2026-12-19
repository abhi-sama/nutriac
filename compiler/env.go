package compiler

import (
	"fmt"
	"os"
	"runtime"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

const (
	maxEnvGrants     = 64
	maxEnvNameBytes  = 128
	maxEnvValueBytes = 64 << 10
)

type envValue struct {
	value   string
	present bool
}

func validEnvName(name string) bool {
	if len(name) == 0 || len(name) > maxEnvNameBytes {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}

// ValidateEnvGrants validates an allowlist without reading the host.
func ValidateEnvGrants(names []string) error {
	if len(names) > maxEnvGrants {
		return fmt.Errorf("at most %d --allow-env grants are allowed", maxEnvGrants)
	}
	for _, name := range names {
		// Never echo the option value: a caller could accidentally pass NAME=value.
		if !validEnvName(name) {
			return fmt.Errorf("--allow-env requires a portable variable name (1–%d ASCII bytes; letters or underscore first, then letters, digits or underscore)", maxEnvNameBytes)
		}
	}
	return nil
}

func prepareEnvSnapshot(names []string, testFixture bool) (map[string]envValue, error) {
	if len(names) == 0 {
		return nil, nil
	}
	if testFixture || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		return nil, fmt.Errorf("--allow-env is only available for native script runs")
	}
	return snapshotEnvironment(names, os.LookupEnv)
}

func snapshotEnvironment(names []string, lookup func(string) (string, bool)) (map[string]envValue, error) {
	if err := ValidateEnvGrants(names); err != nil {
		return nil, err
	}
	values := make(map[string]envValue, len(names))
	remaining := maxEnvValueBytes
	for _, name := range names {
		if _, seen := values[name]; seen {
			continue
		}
		value, present := lookup(name)
		if len(value) > remaining {
			return nil, fmt.Errorf("granted environment values exceed the combined 64 KiB limit")
		}
		if !utf8.ValidString(value) {
			return nil, fmt.Errorf("granted environment values must be valid UTF-8")
		}
		remaining -= len(value)
		values[name] = envValue{value: value, present: present}
	}
	return values, nil
}

func envModule() *module {
	return &module{name: "env", native: map[string]builtin{
		"Lookup": (*machine).lookupEnvironment,
	}}
}

func (m *machine) lookupEnvironment(at token.Pos, args []any) any {
	fail := func(message string) {
		panic(&token.Diagnostic{At: at, Code: token.InvalidEnvLookup, Message: "env.Lookup: " + message})
	}
	if len(args) != 1 {
		fail("expected one String variable name")
	}
	name, ok := args[0].(string)
	if !ok || !validEnvName(name) {
		fail("expected a portable String variable name")
	}
	entry, granted := m.env[name]
	if !granted {
		if m.embedded != nil {
			fail("environment access is unavailable in embedded runs")
		}
		panic(&token.Diagnostic{
			At: at, Code: token.InvalidEnvLookup, MissingGrant: true,
			Message: fmt.Sprintf("env.Lookup: variable %q is not granted", name),
		})
	}
	if !entry.present {
		return inputResult{failure: &inputFailure{code: "not_found", message: "granted environment variable is not set"}}
	}
	return inputResult{value: entry.value}
}
