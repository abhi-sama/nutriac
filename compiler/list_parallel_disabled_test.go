//go:build !nutria_experimental_parallel

package compiler

import "testing"

func TestDefaultListDoesNotExportParallelExperiment(t *testing.T) {
	mod := listModule()
	for _, name := range []string{"Map", "Filter", "ParallelMap", "ParallelFilter"} {
		if _, ok := mod.native[name]; ok {
			t.Fatalf("experimental list.%s must not be present in default builds", name)
		}
	}
}
