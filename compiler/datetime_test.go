package compiler

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestDatetimeValidAndRoundTrip(t *testing.T) {
	for _, tc := range []struct{ input, format, utc string }{
		{"2026-07-01T09:00:00-07:00[America/Los_Angeles]", "2026-07-01T09:00:00-07:00[America/Los_Angeles]", "2026-07-01T16:00:00Z"},
		{"2026-07-01T16:00:00Z[!America/Los_Angeles]", "2026-07-01T16:00:00Z[!America/Los_Angeles]", "2026-07-01T16:00:00Z"},
		{"2026-07-01T16:00:00-00:00[America/Los_Angeles]", "2026-07-01T16:00:00-00:00[America/Los_Angeles]", "2026-07-01T16:00:00Z"},
		{"2026-07-01T16:00:00+00:00[UTC]", "2026-07-01T16:00:00+00:00[UTC]", "2026-07-01T16:00:00Z"},
		{"2026-11-01T01:30:00-07:00[US/Pacific]", "2026-11-01T01:30:00-07:00[US/Pacific]", "2026-11-01T08:30:00Z"},
		{"2026-11-01T01:30:00-08:00[America/Los_Angeles]", "2026-11-01T01:30:00-08:00[America/Los_Angeles]", "2026-11-01T09:30:00Z"},
		{"2024-02-29t00:00:00.123456780+05:45[Asia/Kathmandu]", "2024-02-29T00:00:00.12345678+05:45[Asia/Kathmandu]", "2024-02-28T18:15:00.12345678Z"},
		{"1969-12-31t23:59:59.999999999z", "1969-12-31T23:59:59.999999999Z", "1969-12-31T23:59:59.999999999Z"},
		{"0000-01-01T00:00:00Z", "0000-01-01T00:00:00Z", "0000-01-01T00:00:00Z"},
		{"9999-12-31T23:59:59.999999999Z", "9999-12-31T23:59:59.999999999Z", "9999-12-31T23:59:59.999999999Z"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, failure, err := parseTimestamp(tc.input)
			if failure != nil || err != nil {
				t.Fatalf("failure=%+v err=%v", failure, err)
			}
			if got.format(false) != tc.format || got.format(true) != tc.utc {
				t.Fatalf("got %s / %s, want %s / %s", got.format(false), got.format(true), tc.format, tc.utc)
			}
			again, failure, err := parseTimestamp(got.format(false))
			if failure != nil || err != nil || *again != *got {
				t.Fatalf("round trip: got %+v, failure=%+v, err=%v", again, failure, err)
			}
		})
	}
}

func TestDatetimeRejectedInputs(t *testing.T) {
	for _, tc := range []struct{ input, code string }{
		{"", "invalid_timestamp"},
		{"2026-07-01", "invalid_timestamp"},
		{"2026-07-01T16:00:00", "invalid_timestamp"},
		{"2026-11-01T01:30:00[America/Los_Angeles]", "invalid_timestamp"},
		{" 2026-07-01T16:00:00Z", "invalid_timestamp"},
		{"2026-07-01T16:00:00Z ", "invalid_timestamp"},
		{"2026-07-01 16:00:00Z", "invalid_timestamp"},
		{"2026-07-01T16:00:00,1Z", "invalid_timestamp"},
		{"2026-07-01T16:00:00.Z", "invalid_timestamp"},
		{"2026-07-01T16:00:00+24:00", "invalid_timestamp"},
		{"2026-07-01T16:00:00+07:60", "invalid_timestamp"},
		{"2026-02-29T00:00:00Z", "invalid_timestamp"},
		{"2026-07-01T24:00:00Z", "invalid_timestamp"},
		{"2026-07-01T00:00:00Z[America/../UTC]", "invalid_timestamp"},
		{"2026-07-01T00:00:00Z[America//Toronto]", "invalid_timestamp"},
		{"2026-07-01T00:00:00Z[!]", "invalid_timestamp"},
		{"2026-07-01T00:00:00Z[UTC", "invalid_timestamp"},
		{"2026-07-01T00:00:00Z[UTC]garbage", "invalid_timestamp"},
		{"2026-07-01T00:00:00Z[Local]", "unknown_time_zone"},
		{"2026-07-01T00:00:00Z[!Mars/Olympus]", "unknown_time_zone"},
		{"2026-07-01T00:00:00Z[utc]", "unknown_time_zone"},
		{"2026-07-01T09:00:00-08:00[America/Los_Angeles]", "offset_zone_mismatch"},
		{"2026-07-01T09:00:00-08:00[!America/Los_Angeles]", "offset_zone_mismatch"},
		{"2026-07-01T16:00:00+00:00[America/Los_Angeles]", "offset_zone_mismatch"},
		{"2026-03-08T02:30:00-08:00[America/Los_Angeles]", "offset_zone_mismatch"},
		{"2026-03-08T02:30:00-07:00[America/Los_Angeles]", "offset_zone_mismatch"},
		{"2026-07-01T00:00:00Z[UTC][u-ca=hebrew]", "unsupported_annotation"},
		{"2026-07-01T00:00:00Z[!u-ca=hebrew]", "unsupported_annotation"},
		{"2026-07-01T00:00:00Z[+00:00]", "unsupported_annotation"},
		{"2026-07-01T00:00:00Z[UTC][UTC]", "unsupported_annotation"},
		{"2016-12-31T23:59:60Z", "unsupported_leap_second"},
		{"2026-07-01T16:00:00.1234567890Z", "unsupported_precision"},
		{"0000-01-01T00:00:00+00:01", "timestamp_out_of_range"},
		{"9999-12-31T23:59:59-00:01", "timestamp_out_of_range"},
		{strings.Repeat("x", 257), "timestamp_too_long"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, failure, err := parseTimestamp(tc.input)
			if got != nil || failure == nil || failure.code != tc.code || err != nil {
				t.Fatalf("got %+v, failure=%+v, err=%v; want %s", got, failure, err, tc.code)
			}
		})
	}
}

func TestDatetimeBuiltins(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import datetime
fun Main() {
    let first = datetime.Parse("2026-11-01T01:30:00-07:00[America/Los_Angeles]")
    let second = datetime.Parse("2026-11-01T01:30:00-08:00[America/Los_Angeles]")
    match datetime.TryParse("2026-11-01T08:30:00Z") {
        ok(utc) { Println(datetime.Compare(first, utc)) }
        err(code, _) { Println(code) }
    }
    Println(datetime.Compare(first, second), datetime.Compare(second, first))
    Println(datetime.Format(first), datetime.FormatUTC(second))
    match datetime.TryParse("2026-11-01") {
        ok(_) { Println("unexpected success") }
        err(code, _) { Println(code) }
    }
}
`)
	if got := Check(entry, nil).Diagnostics; len(got) != 0 {
		t.Fatalf("check rejected datetime builtins: %v", got)
	}
	var out bytes.Buffer
	if err := RunWithOptions(entry, &out, RunOptions{}); err != nil {
		t.Fatal(err)
	}
	const want = "0\n-1 1\n2026-11-01T01:30:00-07:00[America/Los_Angeles] 2026-11-01T09:30:00Z\ninvalid_timestamp\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestDatetimeScalarPatternsFallThrough(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import datetime
fun Main() {
    let value = datetime.Parse("2026-12-19T00:00:00Z")
    match value {
        case null { Println("missing") }
        case "2026-12-19T00:00:00Z" { Println("string") }
        else { Println("present") }
    }
    match (value, 1) {
        case (null, 1) { Println("missing tuple value") }
        case (_, 1) { Println("present tuple value") }
        else { Println("unexpected tuple") }
    }
}
`)
	var out bytes.Buffer
	const want = "present\npresent tuple value\n"
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("got %q, %v; want %q", out.String(), err, want)
	}
}

func TestDatetimeBuiltinDiagnostics(t *testing.T) {
	for _, tc := range []struct{ expr, code, message string }{
		{"datetime.Parse(\"bad\")", token.InvalidDatetime, "invalid_timestamp"},
		{"datetime.TryParse(3)", token.InvalidDatetime, "expects String"},
		{"datetime.TryParse()", token.InvalidDatetime, "one String"},
		{"datetime.Format(null)", token.InvalidDatetime, "expects Timestamp"},
		{"datetime.Compare(null, null)", token.InvalidDatetime, "expects two Timestamps"},
		{"a == a", token.InvalidDatetime, "use datetime.Compare"},
		{"null != a", token.InvalidDatetime, "use datetime.Compare"},
		{"json.Dumps(a)", "", "cannot encode timestamp as JSON"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", `pkg main
import (datetime, enc/json)
fun Main() {
    let a = datetime.Parse("2026-07-01T16:00:00Z")
    let _ = `+tc.expr+`
}
`)
			var out bytes.Buffer
			var d *token.Diagnostic
			err := RunWithOptions(entry, &out, RunOptions{})
			if !errors.As(err, &d) || d.At.Line != 5 || tc.code != "" && d.Code != tc.code ||
				!strings.Contains(d.Message, tc.message) || out.Len() != 0 {
				t.Fatalf("err=%v out=%q, want line 5 and %q", err, out.String(), tc.message)
			}
		})
	}
}

func TestDatetimePinnedData(t *testing.T) {
	t.Setenv("TZ", "Asia/Tokyo")
	t.Setenv("ZONEINFO", t.TempDir())
	zones, err := unpackDatetimeZones(pinnedZoneData)
	if err != nil || len(zones) != 598 {
		t.Fatalf("archive length=%d: %v", len(zones), err)
	}
	for name := range zones {
		if !validTimestampZone(name) {
			t.Errorf("pinned zone cannot be named: %s", name)
		}
		if _, known, err := lookupDatetimeZone(name); !known || err != nil {
			t.Errorf("cannot load %s from pinned data: %v", name, err)
		}
	}
}

func FuzzDatetimeRoundTrip(f *testing.F) {
	for _, seed := range []string{
		"", "2026-11-01T01:30:00-07:00[!America/Los_Angeles]",
		"2024-02-29t00:00:00.123456780+05:45[Asia/Kathmandu]", "1969-12-31T23:59:59.999999999-00:00",
		"0000-01-01T00:00:00+00:01", "2026-11-01", "2026-07-01T16:00:00Z[u-ca=hebrew]",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		first, failure, err := parseTimestamp(input)
		if err != nil {
			t.Fatal(err)
		}
		if failure != nil {
			return
		}
		for _, utc := range []bool{false, true} {
			second, failure, err := parseTimestamp(first.format(utc))
			if failure != nil || err != nil || !first.instant.Equal(second.instant) ||
				!utc && *first != *second {
				t.Fatalf("round trip failed for %q (UTC=%v): %v, %v", input, utc, failure, err)
			}
		}
	})
}

func BenchmarkDatetime(b *testing.B) {
	const named = "2026-11-01T01:30:00.123456789-07:00[America/Los_Angeles]"
	const offset = "2026-11-01T01:30:00.123456789-07:00"
	value, _, _ := parseTimestamp(named) // Exclude one-time database loading.
	for _, tc := range []struct{ name, input string }{{"ParseOffset", offset}, {"ParseNamedWarm", named}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_, failure, err := parseTimestamp(tc.input)
				if failure != nil || err != nil {
					b.Fatal(failure, err)
				}
			}
		})
	}
	b.Run("FormatNamed", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if value.format(false) != named {
				b.Fatal("unexpected format")
			}
		}
	})
}
