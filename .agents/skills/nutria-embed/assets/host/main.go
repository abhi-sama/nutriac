package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nutria-lang/nutriac"
)

const program = `pkg main
import host/release
fun Main() {
    match release.Publish("revision-42") {
        ok(accepted) -> Println(accepted)
        err(code, _) -> Println(code)
    }
}
`

type publisher struct {
	writes int
	ready  bool
}

func options(p *publisher, approvedRevision string, out *bytes.Buffer) nutria.RunOptions {
	return nutria.RunOptions{
		Source: program,
		Stdout: out,
		HostModules: []nutria.HostModule{{
			Path: "host/release",
			Functions: []nutria.HostFunction{{
				Name: "Publish", Params: []string{"String"}, Result: "Bool",
				Effects: []string{"release.publish"},
				Call: func(ctx context.Context, args []any) nutria.HostResult {
					if ctx.Err() != nil || !p.ready {
						return nutria.HostResult{Code: "not_ready"}
					}
					// Demonstration only: the trusted provider owns the effect.
					p.writes++
					return nutria.HostResult{Value: true}
				},
			}},
		}},
		HostGrants: map[string]nutria.HostGrant{
			"host/release.Publish": func(ctx context.Context, args []any) bool {
				return ctx.Err() == nil && strings.TrimSpace(approvedRevision) != "" && args[0].(string) == approvedRevision
			},
		},
		HostCallLimit: 1,
	}
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	p := &publisher{ready: true}
	var out bytes.Buffer
	opts := options(p, "revision-42", &out)
	_, err := nutria.CheckHost(ctx, opts)
	if err != nil || p.writes != 0 {
		fmt.Fprintln(os.Stderr, "preflight did not remain inert", err)
		os.Exit(1)
	}
	if err := nutria.Run(ctx, opts); err != nil {
		var diag *nutria.Diagnostic
		if errors.As(err, &diag) {
			fmt.Fprintln(os.Stderr, diag.Code)
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
	fmt.Printf("%sprovider writes: %d\n", out.String(), p.writes)
}
