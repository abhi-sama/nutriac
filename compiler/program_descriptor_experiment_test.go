//go:build nutria_experimental_prepared_program

package compiler

import (
	"runtime/debug"
	"testing"
)

func TestProgramBuildModuleReplacement(t *testing.T) {
	const module = "github.com/nutria-lang/nutriac"
	for _, tc := range []struct {
		name               string
		replacement        *debug.Module
		path, version, sum string
	}{
		{"normal", nil, "", "v0.1.0", "h1:original"},
		{"fork", &debug.Module{Path: "example.com/fork", Version: "v0.2.0", Sum: "h1:fork"}, "example.com/fork", "v0.2.0", "h1:fork"},
		{"local", &debug.Module{Path: "../local"}, "../local", "unknown", "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := ProgramBuildIdentity{Module: module, Version: "unknown", ModuleSum: "unknown", Revision: "unknown"}
			info := &debug.BuildInfo{
				Main:     debug.Module{Path: "example.com/host"},
				Deps:     []*debug.Module{{Path: module, Version: "v0.1.0", Sum: "h1:original", Replace: tc.replacement}},
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "host-revision"}},
			}
			applyProgramModuleIdentity(&b, info)
			if b.Module != module || b.ReplacementModule != tc.path || b.Version != tc.version || b.ModuleSum != tc.sum || b.Revision != "unknown" {
				t.Fatal(b)
			}
		})
	}
}

// Feature identity must not depend on debug build info carrying -tags.
func TestProgramBuildTypedJSONFeature(t *testing.T) {
	found := false
	for _, feature := range programBuildIdentity().Features {
		if feature == "nutria_experimental_typed_json" {
			found = true
		}
	}
	if found != typedJSONEnabled {
		t.Fatalf("typed JSON feature=%t, enabled=%t", found, typedJSONEnabled)
	}
}
