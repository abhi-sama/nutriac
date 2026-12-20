package compiler

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestDatetimeElapsedDuration(t *testing.T) {
	for _, tc := range []struct {
		name, start, end string
		want             durationValue
	}{
		{"quarter second", "2026-07-01T12:00:00Z", "2026-07-01T12:00:00.25Z", durationValue{0, 250000000}},
		{"borrow second", "2026-07-01T12:00:00.75Z", "2026-07-01T12:00:02Z", durationValue{1, 250000000}},
		{"Unix epoch crossing", "1969-12-31T23:59:59.999999999Z", "1970-01-01T00:00:00Z", durationValue{0, 1}},
		{"equal instant", "2026-07-01T09:00:00-07:00[America/Los_Angeles]", "2026-07-01T16:00:00Z", durationValue{}},
		{"DST repeated hour", "2026-11-01T01:30:00-07:00[America/Los_Angeles]", "2026-11-01T01:30:00-08:00[America/Los_Angeles]", durationValue{3600, 0}},
		{"DST skipped hour", "2026-03-08T01:30:00-08:00[America/Los_Angeles]", "2026-03-08T03:30:00-07:00[America/Los_Angeles]", durationValue{3600, 0}},
		{"full timestamp range", "0000-01-01T00:00:00Z", "9999-12-31T23:59:59.999999999Z", durationValue{315569519999, 999999999}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start, f, err := parseTimestamp(tc.start)
			if f != nil || err != nil {
				t.Fatalf("could not parse start: %+v, %v", f, err)
			}
			end, f, err := parseTimestamp(tc.end)
			if f != nil || err != nil {
				t.Fatalf("could not parse end: %+v, %v", f, err)
			}
			if got := elapsedDuration(start.instant, end.instant); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
			reverse := durationValue{-tc.want.seconds, -tc.want.remainder}
			if got := elapsedDuration(end.instant, start.instant); got != reverse {
				t.Fatalf("reverse: got %+v, want %+v", got, reverse)
			}
		})
	}
}

func TestDatetimeDurationBuiltins(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import datetime

fun Main() {
    let start = datetime.Parse("2026-07-01T12:00:00.250Z")
    let end = datetime.Parse("2026-07-01T12:00:00Z")
    let duration = datetime.Between(start, end)
    let (seconds, remainder) = datetime.DurationParts(duration)
    Println(seconds, remainder)
    Println(duration)
}
`)
	if got := Check(entry, nil).Diagnostics; len(got) != 0 {
		t.Fatalf("checker rejected duration builtins: %v", got)
	}
	var out bytes.Buffer
	if err := RunWithOptions(entry, &out, RunOptions{}); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "0 -250000000\n<duration>\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDatetimeDurationInvalidUse(t *testing.T) {
	for _, tc := range []struct{ expr, message string }{
		{`datetime.Between()`, "expects two Timestamp"},
		{`datetime.Between(0, 1)`, "got integer and integer"},
		{`datetime.DurationParts()`, "expects one Duration"},
		{`datetime.DurationParts(datetime.Parse("2026-07-01T12:00:00Z"))`, "got timestamp"},
		{`datetime.Between(epoch, epoch) == 0`, "durations do not support =="},
		{`0 != datetime.Between(epoch, epoch)`, "durations do not support !="},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", `pkg main
import datetime
fun Main() {
    let epoch = datetime.Parse("1970-01-01T00:00:00Z")
    Println(`+tc.expr+`)
}
`)
			var out bytes.Buffer
			err := RunWithOptions(entry, &out, RunOptions{})
			var diag *token.Diagnostic
			if !errors.As(err, &diag) || diag.Code != token.InvalidDatetime || !strings.Contains(diag.Message, tc.message) || out.Len() != 0 {
				t.Fatalf("got error %v and output %q, want N3032 with %q", err, out.String(), tc.message)
			}
		})
	}
}
