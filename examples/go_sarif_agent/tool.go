package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"

	nutria "github.com/nutria-lang/nutriac"
	"github.com/tmc/langchaingo/tools"
)

const (
	maxCalls      = 2 // First attempt, plus one repair.
	maxToolInput  = 32 << 10
	maxReportSize = 4 << 10
	reportPath    = "summary.json"
)

type submission struct {
	Source string   `json:"source"`
	Args   []string `json:"args,omitempty"`
}

type report struct {
	Counts map[string]int `json:"counts"`
}

type observation struct {
	Status string  `json:"status"`
	Code   string  `json:"code,omitempty"`
	Line   int     `json:"line,omitempty"`
	Column int     `json:"column,omitempty"`
	Report *report `json:"report,omitempty"`
}

type attemptOutput struct {
	published bool
	denied    bool
	body      string
	// Only a trusted host/test may cancel immediately after publication.
	afterPublish func()
}

func (out *attemptOutput) CreateFile(ctx context.Context, name, contents string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if out.denied || name != reportPath {
		out.denied = true
		return fs.ErrPermission
	}
	if out.published {
		return fs.ErrExist
	}
	if len(contents) > maxReportSize {
		return errors.New("report exceeds host limit")
	}
	out.body = contents
	out.published = true
	if out.afterPublish != nil {
		out.afterPublish()
	}
	return nil
}

type attempt struct {
	code   string
	output attemptOutput
}

type reportTool struct {
	inputs       fs.FS
	allowedKeys  map[string]bool
	calls        int
	attempts     []*attempt
	report       *report
	nutriaTime   time.Duration
	afterPublish func()
}

var _ tools.Tool = (*reportTool)(nil)

func (*reportTool) Name() string { return "run_report" }
func (*reportTool) Description() string {
	return `Run one Nutria program. Action Input must be a single JSON object: {"source":"Nutria source with escaped line breaks","args":[]}. No markdown fences. The source must create summary.json with {"counts":{"group":positiveInteger}}. Read only the named job inputs. If status is repairable, correct the program once. Stop after status ok.`
}

func (t *reportTool) Call(ctx context.Context, input string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if t.report != nil || t.calls >= maxCalls {
		return "", errors.New("run_report tool call limit reached")
	}
	t.calls++
	a := &attempt{output: attemptOutput{afterPublish: t.afterPublish}}
	t.attempts = append(t.attempts, a)
	var req submission
	if len(input) > maxToolInput || decodeExact(input, &req) != nil || strings.TrimSpace(req.Source) == "" {
		a.code = "invalid_submission"
		return emitObservation(observation{Status: "repairable", Code: a.code})
	}

	runCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	start := time.Now()
	err := nutria.Run(runCtx, nutria.RunOptions{
		Source: req.Source, Args: req.Args, ReadFS: t.inputs, CreateFS: &a.output,
	})
	t.nutriaTime += time.Since(start)
	// Do not present a published artifact as a successful result if execution
	// was canceled or its deadline elapsed, even if the file is complete.
	if err := runCtx.Err(); err != nil {
		a.code = "canceled_or_deadline"
		return "", err
	}
	if a.output.denied {
		a.code = "output_denied"
		return "", errors.New("output path denied by the job profile")
	}
	if err != nil {
		var d *nutria.Diagnostic
		if errors.As(err, &d) {
			a.code = d.Code
			switch d.Code {
			case "N1001", "N1002", "N2001", "N2002", "N2003", "N2004", "N2005", "N3023":
				return emitObservation(observation{Status: "repairable", Code: d.Code, Line: d.At.Line, Column: d.At.Column})
			}
			return "", fmt.Errorf("Nutria stopped with %s at %d:%d", d.Code, d.At.Line, d.At.Column)
		}
		a.code = "runtime_error"
		return "", err
	}

	var candidate report
	valid := a.output.published && decodeExact(a.output.body, &candidate) == nil && candidate.Counts != nil
	for label, count := range candidate.Counts {
		if !t.allowedKeys[label] || count < 1 || count > 10000 {
			valid = false
			break
		}
	}
	if !valid {
		a.code = "invalid_report"
		return emitObservation(observation{Status: "repairable", Code: a.code})
	}
	t.report = &candidate
	a.code = "ok"
	return emitObservation(observation{Status: "ok", Report: &candidate})
}

func decodeExact(input string, target any) error {
	dec := json.NewDecoder(strings.NewReader(input))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("expected exactly one JSON value")
	}
	return nil
}

func emitObservation(obs observation) (string, error) {
	data, err := json.Marshal(obs)
	return string(data), err
}
