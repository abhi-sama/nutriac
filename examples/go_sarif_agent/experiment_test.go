package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/tmc/langchaingo/llms/fake"
)

func fixturesForTest(t *testing.T) fixtureSet {
	t.Helper()
	f, err := loadFixtures()
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestExecutorReportsMatchIndependentGoAndGolden(t *testing.T) {
	golden := []map[string]int{{"R-A": 2, "R-B": 1}, {"api": 2, "worker": 2, "docs": 1}}
	f := fixturesForTest(t)
	for i, trial := range trials {
		t.Run(trial.name, func(t *testing.T) {
			program, err := embeddedFixtures.ReadFile("scripts/" + trial.script)
			if err != nil {
				t.Fatal(err)
			}
			responses := []string{action(string(program)), "Final Answer: I claim 999 results"}
			wantCalls := 1
			if i == 0 {
				responses = append([]string{action("pkg main\nfun Main( {")}, responses...)
				wantCalls++
			}
			model := &measuredModel{Model: fake.NewFakeLLM(responses)}
			tool := f.tool()
			got, err := execute(context.Background(), model, tool, trial.question)
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(got.Counts, golden[i]) || !maps.Equal(got.Counts, trial.baseline(f)) {
				t.Fatalf("got %v; Go=%v; golden=%v", got.Counts, trial.baseline(f), golden[i])
			}
			if tool.calls != wantCalls || model.calls != wantCalls+1 {
				t.Fatalf("calls=%d model=%d", tool.calls, model.calls)
			}
			if i == 0 && tool.attempts[0].code != "N1001" {
				t.Fatalf("first attempt did not record syntax error: %+v", tool.attempts[0])
			}
		})
	}
}

func TestExecutorPolicyDenialStopsInsteadOfRepair(t *testing.T) {
	f := fixturesForTest(t)
	cases := []struct{ name, src, code string }{
		{"network", "pkg main\nimport net/http\nfun Main() { http.TryGetJSON(\"https://example.org/\") }", "N3004"},
		{"environment", "pkg main\nimport os/env\nfun Main() { env.Lookup(\"HOME\") }", "N3015"},
		{"output", `pkg main
import io/text
fun Main() {
    text.TryCreate("other.txt", "no")
    text.TryCreate("summary.json", "{\"counts\":{}}")
}`, "output_denied"},
		{"step_limit", "pkg main\nfun Main() { for true {} }", "N3022"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tool := f.tool()
			model := &measuredModel{Model: fake.NewFakeLLM([]string{action(tc.src), "Final Answer: shouldn't run"})}
			_, err := execute(context.Background(), model, tool, trials[0].question)
			if err == nil || model.calls != 1 || tool.calls != 1 || tool.attempts[0].code != tc.code ||
				tool.report != nil || tool.attempts[0].output.published {
				t.Fatalf("error=%v tool=%+v model_calls=%d", err, tool, model.calls)
			}
		})
	}
}

func TestNoAmbientFileFallback(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("ambient.txt", []byte("this file is not granted"), 0600); err != nil {
		t.Fatal(err)
	}
	tool := fixturesForTest(t).tool()
	got, err := tool.Call(context.Background(), strings.TrimPrefix(action("pkg main\nimport io/text\nfun Main() { text.Load(\"ambient.txt\") }"), "Action: run_report\nAction Input: "))
	if err != nil || !strings.Contains(got, "N3023") || strings.Contains(got, "not granted") {
		t.Fatalf("observation=%s error=%v", got, err)
	}
}

func TestCanceledArtifactIsNotAResult(t *testing.T) {
	tool := fixturesForTest(t).tool()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tool.afterPublish = cancel
	program, err := embeddedFixtures.ReadFile("scripts/rules.nutria")
	if err != nil {
		t.Fatal(err)
	}
	model := fake.NewFakeLLM([]string{action(string(program)), "Final Answer: shouldn't run"})
	_, err = execute(ctx, model, tool, trials[0].question)
	if !errors.Is(err, context.Canceled) || tool.report != nil || tool.calls != 1 || !tool.attempts[0].output.published {
		t.Fatalf("error=%v tool=%+v", err, tool)
	}
	// This is a separate host run, not automatic cancellation retry.
	next := fixturesForTest(t).tool()
	got, err := execute(context.Background(), fake.NewFakeLLM([]string{action(string(program)), "Final Answer: done"}), next, trials[0].question)
	if err != nil || !maps.Equal(got.Counts, map[string]int{"R-A": 2, "R-B": 1}) {
		t.Fatalf("fresh run: got=%v err=%v", got, err)
	}
}

func TestTwoCallCapAndAgentCannotSupplyGrants(t *testing.T) {
	tool := fixturesForTest(t).tool()
	model := &measuredModel{Model: fake.NewFakeLLM([]string{
		"Action: run_report\nAction Input: {\"source\":\"x\",\"httpsHosts\":[\"example.org\"]}",
		action("pkg main\nfun Main( {"),
		action("pkg main\nfun Main() {}"),
	})}
	_, err := execute(context.Background(), model, tool, trials[0].question)
	if err == nil || !strings.Contains(err.Error(), "tool call limit") ||
		tool.calls != 2 || len(tool.attempts) != 2 || tool.attempts[0].code != "invalid_submission" ||
		tool.attempts[1].code != "N1001" || tool.report != nil {
		t.Fatalf("error=%v tool=%+v", err, tool)
	}
}

func TestAgentCannotInventReportOrReturnFreeformArtifact(t *testing.T) {
	f := fixturesForTest(t)
	for _, responses := range [][]string{
		{"Final Answer: I claim success"},
		{action(`pkg main
import io/text
fun Main() {
    text.TryCreate("summary.json", "{\"counts\":{\"unapproved-key\":1}}")
}`), "Final Answer: I claim success"},
	} {
		tool := f.tool()
		_, err := execute(context.Background(), fake.NewFakeLLM(responses), tool, trials[0].question)
		if err == nil || tool.report != nil {
			t.Fatalf("unvalidated agent report: %+v", tool)
		}
	}
}
