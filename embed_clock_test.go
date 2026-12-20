package nutria_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	nutria "github.com/nutria-lang/nutriac"
)

func TestEmbeddedClockIsOptInAndInjectable(t *testing.T) {
	var out bytes.Buffer
	options := nutria.RunOptions{Stdout: &out, Source: `pkg main
import datetime
fun Current() datetime.Timestamp {
    ret datetime.Now()
}
fun Main() {
    let first = Current()
    let second = Current()
    Println(datetime.Format(first))
    let (seconds, remainder) = datetime.DurationParts(datetime.Between(first, second))
    Println(seconds, remainder)
}
`}
	err := nutria.Run(context.Background(), options)
	var diag *nutria.Diagnostic
	if !errors.As(err, &diag) || diag.Code != "N3033" || out.Len() != 0 {
		t.Fatalf("expected clock denial, got %v and %q", err, &out)
	}
	fixed := time.Date(2026, 7, 1, 9, 0, 0, 123456789, time.FixedZone("provided", -7*3600))
	calls := 0
	options.Clock = func() time.Time {
		defer func() { calls++ }()
		return fixed.Add(-time.Duration(calls) * 250 * time.Millisecond)
	}
	err = nutria.Run(context.Background(), options)
	if err != nil || calls != 2 || out.String() != "2026-07-01T16:00:00.123456789Z\n0 -250000000\n" {
		t.Fatalf("calls=%d stdout=%q err=%v", calls, &out, err)
	}

	out.Reset()
	options.Clock = func() time.Time { return time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }
	err = nutria.Run(context.Background(), options)
	if !errors.As(err, &diag) || diag.Code != "N3032" || out.Len() != 0 {
		t.Fatalf("expected out-of-range clock diagnostic, got %v and %q", err, &out)
	}
}
