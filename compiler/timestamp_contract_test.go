package compiler

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

const timestampExample = `"2026-12-19T00:00:00Z"`

func TestTimestampContractsAcrossAliases(t *testing.T) {
	root := t.TempDir()
	source(t, root, "waiver.nutria", `pkg main
import datetime as dt
rec Waiver { expiresAt: dt.Timestamp }
rec Timestamp { text: String }
fun Own(value: Timestamp) Timestamp { ret value }
fun ParseExpiry(text: String) dt.Timestamp { ret dt.Parse(text) }
Waiver::Expires(self) dt.Timestamp { ret self.expiresAt }
Waiver::WithExpiry(self, value: dt.Timestamp) Waiver {
    ret Waiver { ...self, expiresAt: value }
}`)
	entry := source(t, root, "main.nutria", `pkg main
import datetime
fun RoundTrip(x: datetime.Timestamp) datetime.Timestamp { ret x }
fun Main() {
    let w = Waiver { expiresAt: ParseExpiry(`+timestampExample+`) }
    let typed = RoundTrip(w.Expires())
    Println(datetime.FormatUTC(typed))
    let local = Own(Timestamp { text: "local record" })
    Println(local.text)
    match datetime.TryParse(`+timestampExample+`) {
        ok(t) { Println(datetime.Compare(w.WithExpiry(t).Expires(), typed)) }
        err(code, _) { Println(code) }
    }
}`)
	if got := Check(entry, nil).Diagnostics; len(got) != 0 {
		t.Fatalf("check: %v", got)
	}
	var buf bytes.Buffer
	const want = "2026-12-19T00:00:00Z\nlocal record\n0\n"
	if err := Run(entry, &buf); err != nil || buf.String() != want {
		t.Fatalf("run = %q, %v; want %q", buf.String(), err, want)
	}
}

func TestCheckTimestampContractMismatches(t *testing.T) {
	const setup = `pkg main
import datetime as dt
rec Waiver { expiresAt: dt.Timestamp }
rec Timestamp { text: String }
fun Need(value: dt.Timestamp) {}
fun First(w: Waiver) dt.Timestamp { ret w.expiresAt }
fun Main() {}
`
	for _, tc := range []struct{ name, extra, code, detail string }{
		{"parameter", `fun Bad() { Need("not parsed") }`, token.ContractMismatch, "parameter value expects dt.Timestamp, got String"},
		{"native result argument", `fun Bad() { Need(dt.TryParse(` + timestampExample + `)) }`, token.ContractMismatch, "expects dt.Timestamp, got Result"},
		{"bound result argument", `fun Bad() { let r = dt.TryParse(` + timestampExample + `); Need(r) }`, token.ContractMismatch, "expects dt.Timestamp, got Result"},
		{"return", `fun Bad() dt.Timestamp { ret null }`, token.ReturnContractMismatch, "expects dt.Timestamp, got null"},
		{"result return", `fun Bad() dt.Timestamp { ret dt.TryParse(` + timestampExample + `) }`, token.ReturnContractMismatch, "expects dt.Timestamp, got Result"},
		{"field", `fun Bad() { let _ = Waiver { expiresAt: "not parsed" } }`, token.ContractMismatch, "Waiver.expiresAt expects dt.Timestamp, got String"},
		{"spread field", `fun Bad(w: Waiver) { let _ = Waiver { ...w, expiresAt: false } }`, token.ContractMismatch, "expects dt.Timestamp, got Bool"},
		{"lookalike", `fun Bad(value: Timestamp) dt.Timestamp { ret value }`, token.ReturnContractMismatch, "expects dt.Timestamp, got main.Timestamp"},
		{"not a value", `fun Bad() { Println(dt.Timestamp) }`, token.UndefinedName, "dt does not export Timestamp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", setup+tc.extra+"\n")
			got := Check(entry, nil).Diagnostics
			if len(got) != 1 || got[0].Code != tc.code || !got[0].Range.Valid() || !strings.Contains(got[0].Message, tc.detail) {
				t.Fatalf("check: %v, want one %s diagnostic containing %q", got, tc.code, tc.detail)
			}
		})
	}
}

func TestTimestampRuntimeBoundariesRemain(t *testing.T) {
	const setup = `pkg main
import datetime
rec Waiver { expiresAt: datetime.Timestamp }
fun Need(t: datetime.Timestamp) {}
fun Unknown(x) { ret x }
`
	for _, tc := range []struct{ name, decl, call, code, detail string }{
		{"parameter", "", `Need(Unknown("raw"))`, token.ContractMismatch, "parameter t expects datetime.Timestamp"},
		{"field", "", `let _ = Waiver { expiresAt: Unknown(null) }`, token.ContractMismatch, "Waiver.expiresAt expects datetime.Timestamp"},
		{"return", `fun Bad() datetime.Timestamp { ret Unknown(0) }`, "let _ = Bad()", token.ReturnContractMismatch, "return contract expects datetime.Timestamp"},
		{"bare return", `fun Bad() datetime.Timestamp { ret }`, "let _ = Bad()", token.ReturnContractMismatch, "no value returned"},
		{"fallthrough", `fun Bad() datetime.Timestamp {}`, "let _ = Bad()", token.ReturnContractMismatch, "no value returned"},
		{"reassignment", `fun Bad(t: datetime.Timestamp) datetime.Timestamp { t = "raw"; ret t }`, `let _ = Bad(datetime.Parse(` + timestampExample + `))`, token.ReturnContractMismatch, "return contract expects datetime.Timestamp"},
		{"opaque equality unchanged", "", `let t = datetime.Parse(` + timestampExample + `); let _ = t == null`, token.InvalidDatetime, "use datetime.Compare"},
		{"check never parses text", "", `Need(datetime.Parse("not a valid timestamp"))`, token.InvalidDatetime, "invalid_timestamp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", setup+tc.decl+"\nfun Main() { "+tc.call+" }\n")
			got := Check(entry, nil).Diagnostics
			if tc.name == "bare return" || tc.name == "fallthrough" {
				if len(got) != 1 || got[0].Code != tc.code || !strings.Contains(got[0].Message, tc.detail) {
					t.Fatalf("expected static missing value: %v", got)
				}
			} else if len(got) != 0 {
				t.Fatalf("check must leave this to runtime: %v", got)
			}
			var diag *token.Diagnostic
			if err := Run(entry, io.Discard); !errors.As(err, &diag) || diag.Code != tc.code || !strings.Contains(diag.Message, tc.detail) {
				t.Fatalf("run: %v, want %s diagnostic containing %q", err, tc.code, tc.detail)
			}
		})
	}
}

func TestTimestampTypeComesFromStandardModule(t *testing.T) {
	root := t.TempDir()
	source(t, root, "custom/model.nutria", `pkg custom
rec Timestamp { text: String }
fun Parse(value: String) Timestamp { ret Timestamp { text: value } }
`)
	entry := source(t, root, "main.nutria", `pkg main
import (custom as datetime, datetime as dt)
fun Need(value: dt.Timestamp) {}
fun Main() { Need(datetime.Parse("not a timestamp")) }
`)
	d := Check(entry, nil).Diagnostics
	if len(d) != 1 || d[0].Code != token.ContractMismatch || !strings.Contains(d[0].Message, "expects dt.Timestamp, got custom.Timestamp") {
		t.Fatalf("checker confused alias with standard package: %v", d)
	}
}

func TestTimestampTypeRequiresQualification(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import datetime
fun Need(t: Timestamp) {}
fun Main() {}
`)
	d := Check(entry, nil).Diagnostics
	if len(d) != 1 || !strings.Contains(d[0].Message, "unknown parameter contract Timestamp") {
		t.Fatalf("bare Timestamp unexpectedly resolved: %v", d)
	}
}
