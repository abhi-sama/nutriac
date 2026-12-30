//go:build !nutria_experimental_typed_json

package compiler

import "testing"

func TestTypedJSONUnavailableByDefault(t *testing.T) {
	for _, x := range []struct {
		mod  *module
		name string
	}{{jsonModule(), "Parse"}, {jsonModule(), "TryParse"}, {resultModule(), "Details"}} {
		if _, ok := x.mod.native[x.name]; ok {
			t.Fatalf("experimental API leaked: %s.%s", x.mod.name, x.name)
		}
		if _, d := Document(x.mod.name + "." + x.name); d == nil {
			t.Fatalf("experimental documentation leaked: %s.%s", x.mod.name, x.name)
		}
	}
}
