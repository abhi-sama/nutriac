package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/tmc/langchaingo/llms/openai"
)

type stubProvider func(*http.Request) (*http.Response, error)

func (f stubProvider) Do(req *http.Request) (*http.Response, error) { return f(req) }

func TestProviderAdapterObservesRepairAndTokenBudgetWithoutNetwork(t *testing.T) {
	program, err := embeddedFixtures.ReadFile("scripts/rules.nutria")
	if err != nil {
		t.Fatal(err)
	}
	answers := []string{action("pkg main\nfun Main( {"), action(string(program)), "Final Answer: done"}
	calls := 0
	client := stubProvider(func(req *http.Request) (*http.Response, error) {
		if calls >= len(answers) {
			t.Fatalf("too many provider calls: %d", calls+1)
		}
		if req.URL.Host != "example.invalid" || req.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected provider request: %s", req.URL)
		}
		var sent struct {
			MaxCompletionTokens int `json:"max_completion_tokens"`
			Messages            []struct{ Content string }
		}
		if err := json.NewDecoder(req.Body).Decode(&sent); err != nil {
			t.Fatal(err)
		}
		if sent.MaxCompletionTokens != 2000 {
			t.Fatalf("unexpected token budget: %d", sent.MaxCompletionTokens)
		}
		var prompt strings.Builder
		for _, message := range sent.Messages {
			prompt.WriteString(message.Content)
		}
		if calls == 1 && !strings.Contains(prompt.String(), `"code":"N1001"`) {
			t.Fatal("the second model turn did not receive the syntax diagnostic")
		}
		if strings.Contains(prompt.String(), "Synthetic finding for the experiment") {
			t.Fatal("raw fixture message leaked into the model prompt")
		}
		body, err := json.Marshal(map[string]any{
			"id":    "stub",
			"model": "stub",
			"choices": []map[string]any{{
				"index":         0,
				"message":       map[string]string{"role": "assistant", "content": answers[calls]},
				"finish_reason": "stop",
			}},
			"usage": map[string]int{"prompt_tokens": 111, "completion_tokens": 17, "total_tokens": 128},
		})
		if err != nil {
			t.Fatal(err)
		}
		calls++
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	model, err := openai.New(openai.WithModel("stub"), openai.WithToken("stub"), openai.WithBaseURL("https://example.invalid/v1"), openai.WithHTTPClient(client))
	if err != nil {
		t.Fatal(err)
	}
	measured := &measuredModel{Model: model}
	report, err := execute(context.Background(), measured, fixturesForTest(t).tool(), trials[0].question)
	if err != nil || report.Counts["R-A"] != 2 || report.Counts["R-B"] != 1 {
		t.Fatalf("report=%v err=%v", report, err)
	}
	if calls != 3 || measured.calls != 3 || !measured.hasUsage ||
		measured.promptTokens != 333 || measured.completionTokens != 51 {
		t.Fatalf("provider_calls=%d measured=%+v", calls, measured)
	}
}
