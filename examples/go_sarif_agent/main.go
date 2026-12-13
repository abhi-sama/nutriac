package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"maps"
	"time"

	"github.com/tmc/langchaingo/agents"
	"github.com/tmc/langchaingo/chains"
	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/llms/fake"
	"github.com/tmc/langchaingo/llms/openai"
	"github.com/tmc/langchaingo/tools"
)

const schemaHint = `Use run_report to compute, not guess. The sources are synthetic.
The allowed files are before.sarif, after.sarif, changed.json. SARIF shape:
runs[].results[] has ruleId, level, baselineState, fingerprints.fixtureId,
and locations[0].physicalLocation.artifactLocation.uri. changed.json is a list of strings.
Nutria: pkg main; fun Main() {...}; import enc/json for json.Load and json.Dumps;
import collections/dict for dict.Get(counts, key, 0); import collections/set for set.New,
set.FromList, set.Add, set.Contains; import io/text for text.Split and text.TryCreate.
Use for value := items { ... }; let counts = {}; counts[key] = value; and match a Result
with ok(_) and err(code, message). Group keys must come from the input. If a tool
observation is repairable, make at most one corrected call. After a successful
tool observation, conclude without calling again. Do not use a tool other than run_report.`

type measuredModel struct {
	llms.Model
	calls, promptTokens, completionTokens int
	hasUsage                              bool
}

func (m *measuredModel) GenerateContent(ctx context.Context, prompt []llms.MessageContent, opts ...llms.CallOption) (*llms.ContentResponse, error) {
	m.calls++
	resp, err := m.Model.GenerateContent(ctx, prompt, append(opts, openai.WithMaxCompletionTokens(2000))...)
	if err == nil && len(resp.Choices) != 0 {
		p, okP := resp.Choices[0].GenerationInfo["PromptTokens"].(int)
		c, okC := resp.Choices[0].GenerationInfo["CompletionTokens"].(int)
		if okP && okC {
			m.hasUsage = true
			m.promptTokens += p
			m.completionTokens += c
		}
	}
	return resp, err
}

func execute(ctx context.Context, model llms.Model, tool *reportTool, question string) (report, error) {
	available := []tools.Tool{tool}
	agent := agents.NewOneShotAgent(model, available)
	executor := agents.NewExecutor(agent, agents.WithMaxIterations(3))
	_, err := chains.Run(ctx, executor, question+"\n\n"+schemaHint)
	if err != nil {
		return report{}, err
	}
	if tool.report == nil {
		return report{}, fmt.Errorf("agent finished without a validated report")
	}
	// The final text from the agent is not the CI result.
	return *tool.report, nil
}

func action(source string) string {
	request, _ := json.Marshal(submission{Source: source})
	return "Action: run_report\nAction Input: " + string(request)
}

func runTrial(t trial, f fixtureSet, live llms.Model, repair bool) error {
	var model llms.Model
	if live == nil {
		program, err := embeddedFixtures.ReadFile("scripts/" + t.script)
		if err != nil {
			return err
		}
		responses := []string{action(string(program)), "Final Answer: report ready"}
		if repair {
			responses = append([]string{action("pkg main\nfun Main( {")}, responses...)
		}
		model = fake.NewFakeLLM(responses)
	} else {
		model = live
	}
	measured := &measuredModel{Model: model}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tool := f.tool()
	start := time.Now()
	got, err := execute(ctx, measured, tool, t.question)
	if err != nil {
		return fmt.Errorf("%s: %w", t.name, err)
	}
	wall := time.Since(start)
	want := t.baseline(f)
	actual, _ := json.Marshal(got.Counts)
	expected, _ := json.Marshal(want)
	equal := maps.Equal(got.Counts, want)
	repaired := tool.calls > 1
	fmt.Printf("%s: got=%s Go=%s match=%t attempts=%d repaired=%t model_calls=%d nutria=%s total=%s\n",
		t.name, actual, expected, equal, tool.calls, repaired, measured.calls, tool.nutriaTime, wall)
	if measured.hasUsage {
		fmt.Printf("  model tokens: %d input, %d output\n", measured.promptTokens, measured.completionTokens)
	}
	if !equal {
		return fmt.Errorf("%s disagreed with Go baseline", t.name)
	}
	return nil
}

func main() {
	modelName := flag.String("live-model", "", "opt in to an OpenAI model; only synthetic fixtures are used")
	flag.Parse()
	fixtures, err := loadFixtures()
	if err != nil {
		log.Fatal(err)
	}
	var model llms.Model
	if *modelName != "" {
		model, err = openai.New(openai.WithModel(*modelName))
		if err != nil {
			log.Fatal(err)
		}
	} else {
		fmt.Println("Offline: scripted model; measures integration, not model generation quality.")
	}
	failed := false
	for i, trial := range trials {
		if err := runTrial(trial, fixtures, model, model == nil && i == 0); err != nil {
			log.Print(err)
			failed = true
		}
	}
	if failed {
		log.Fatal("experiment did not pass")
	}
}
