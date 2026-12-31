package main

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac"
)

func TestApprovalBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, approved, output string
		ready, missing         bool
		writes                 int
		code                   string
	}{
		{"approved", "revision-42", "true\n", true, false, 1, ""},
		{"stale approval", "revision-41", "", true, false, 0, "N3020"},
		{"padded approval", " revision-42", "", true, false, 0, "N3020"},
		{"missing grant", "", "", true, true, 0, "N3020"},
		{"provider not ready", "revision-42", "not_ready\n", false, false, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			p := &publisher{ready: tc.ready}
			opts := options(p, tc.approved, &out)
			if tc.missing {
				opts.HostGrants = nil
			}
			if _, err := nutria.CheckHost(context.Background(), opts); err != nil || p.writes != 0 || out.Len() != 0 {
				t.Fatalf("preflight: %v, writes=%d, output=%q", err, p.writes, out.String())
			}
			err := nutria.Run(context.Background(), opts)
			if tc.code == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				var diagnostic *nutria.Diagnostic
				if !errors.As(err, &diagnostic) || diagnostic.Code != tc.code {
					t.Fatalf("expected %s: %v", tc.code, err)
				}
			}
			if p.writes != tc.writes || out.String() != tc.output {
				t.Fatalf("writes=%d output=%q", p.writes, out.String())
			}
		})
	}
}

func TestCanceledContextDoesNotWrite(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := &publisher{ready: true}
	var out bytes.Buffer
	if err := nutria.Run(ctx, options(p, "revision-42", &out)); !errors.Is(err, context.Canceled) || p.writes != 0 {
		t.Fatalf("error=%v writes=%d", err, p.writes)
	}
}

func TestBlankRevisionDoesNotWrite(t *testing.T) {
	for _, blank := range []string{"", " ", "\t", "\u00a0"} {
		var out bytes.Buffer
		p := &publisher{ready: true}
		opts := options(p, blank, &out)
		opts.Source = strings.Replace(program, "\"revision-42\"", strconv.QuoteToGraphic(blank), 1)
		err := nutria.Run(context.Background(), opts)
		var diagnostic *nutria.Diagnostic
		if !errors.As(err, &diagnostic) || diagnostic.Code != "N3020" || p.writes != 0 || out.Len() != 0 {
			t.Errorf("blank %q: error=%v writes=%d output=%q", blank, err, p.writes, out.String())
		}
	}
}
