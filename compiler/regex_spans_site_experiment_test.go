// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0
//go:build nutria_experimental_regex_spans && (darwin || linux)

package compiler

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const (
	inlineBaseline     = "Suffix"
	inlineHoisted      = "Hoisted"
	inlineSpans        = "Spans"
	inlineNarrow       = "Narrow"
	inlineCompact      = "Compact"
	inlineCursor       = "Cursor"
	inlineReuse        = "Reuse"
	inlineReuseDirect  = "ReuseDirect"
	inlineReuseCursor  = "ReuseCursor"
	inlineReuseCompact = "ReuseCompact"
)

// Only overlays the frozen markup source in disposable fixture copies.
// The #166 original and #168 ByteLen archive remain independently pinned.
func regexMarkupVariant(tb testing.TB, mode string) string {
	tb.Helper()
	direct := mode == inlineReuseDirect
	reuse := mode == inlineReuse || direct || mode == inlineReuseCursor || mode == inlineReuseCompact
	switch mode {
	case inlineReuse, inlineReuseDirect:
		mode = inlineHoisted
	case inlineReuseCursor:
		mode = inlineCursor
	case inlineReuseCompact:
		mode = inlineCompact
	}
	src := string(staticSiteRead(tb, "markup.nutria"))
	if mode == inlineBaseline {
		return src
	}
	start := strings.Index(src, "    let pattern = regex.Compile(")
	if start < 0 {
		tb.Fatal("missing pattern")
	}
	stop := start + strings.Index(src[start:], "\n")
	compile := src[start:stop]
	src = src[:start] + src[stop+1:]
	src = strings.Replace(src, "fun formatInline(line: String) String {", "fun formatInline(line: String, pattern) String {", 1)
	// Replace each call, preserving the existing text transform and HTML.
	src = strings.ReplaceAll(src, "Len(text.Split(line, \" \"))), \" \"))", "Len(text.Split(line, \" \"))), \" \"), pattern)")
	src = strings.ReplaceAll(src, "formatInline(line)", "formatInline(line, pattern)")
	if mode == inlineSpans || mode == inlineNarrow || mode == inlineCompact || mode == inlineCursor {
		if mode == inlineNarrow || mode == inlineCompact || mode == inlineCursor {
			compile = strings.Replace(compile, "regex.Compile(", "regex.CompileScan(", 1)
		}
		compile = strings.Replace(compile, "^(.*?)", "", 1)
		compile = strings.Replace(compile, "(.*)$", "", 1)
		begin := strings.Index(src, "    let fragments = []")
		end := strings.Index(src, "    return text.Join(fragments")
		src = src[:begin] + `    let fragments = []
    let scan = regex.Scan(pattern, line, 64)
    for hit := scan["matches"] {
        let groups = hit["groups"]
        list.Append(fragments, escape(hit["before"]))
        if groups[0]["matched"] {
            list.Append(fragments, "<code>" + escape(groups[0]["text"]) + "</code>")
        } elseif groups[1]["matched"] {
            list.Append(fragments, "<strong>" + escape(groups[1]["text"]) + "</strong>")
        } elseif groups[2]["matched"] {
            list.Append(fragments, "<em>" + escape(groups[2]["text"]) + "</em>")
        } else {
            list.Append(fragments, text.Format("<a href=\"{}\">{}</a>", escape(groups[4]["text"]), escape(groups[3]["text"])))
        }
    }
    list.Append(fragments, escape(scan["tail"]))
` + src[end:]
	}
	if mode == inlineCompact || mode == inlineCursor {
		begin := strings.Index(src, "    let fragments = []")
		end := strings.Index(src, "    return text.Join(fragments")
		src = src[:begin] + `    let fragments = []
    let cursor = 0
    for hit := regex.Spans(pattern, line, 64) {
        let (start, end) = hit[0]
        list.Append(fragments, escape(text.ByteSlice(line, cursor, start)))
        let (a, b) = hit[1]
        let (c, d) = hit[2]
        let (e, f) = hit[3]
        if a >= 0 {
            list.Append(fragments, "<code>" + escape(text.ByteSlice(line, a, b)) + "</code>")
        } elseif c >= 0 {
            list.Append(fragments, "<strong>" + escape(text.ByteSlice(line, c, d)) + "</strong>")
        } elseif e >= 0 {
            list.Append(fragments, "<em>" + escape(text.ByteSlice(line, e, f)) + "</em>")
        } else {
            let (g, h) = hit[4]
            let (j, k) = hit[5]
            list.Append(fragments, text.Format("<a href=\"{}\">{}</a>", escape(text.ByteSlice(line, j, k)), escape(text.ByteSlice(line, g, h))))
        }
        cursor = end
    }
    if cursor < text.ByteLen(line) { list.Append(fragments, escape(text.ByteSlice(line, cursor, text.ByteLen(line)))) }
` + src[end:]
	}
	if mode == inlineCursor {
		src = strings.Replace(src, "for hit := regex.Spans(pattern, line, 64) {", `for cursor < text.ByteLen(line) {
        let hit = regex.NextSpan(pattern, line, cursor)
        if hit == null { break }`, 1)
	}
	if mode == inlineSpans || mode == inlineNarrow || mode == inlineCompact || mode == inlineCursor {
		src = strings.Replace(src, "    let fragments = []", "    let input = regex.PrepareText(line)\n    let fragments = []", 1)
		src = strings.ReplaceAll(src, "regex.Scan(pattern, line,", "regex.Scan(pattern, input,")
		src = strings.ReplaceAll(src, "regex.Spans(pattern, line,", "regex.Spans(pattern, input,")
		src = strings.ReplaceAll(src, "regex.NextSpan(pattern, line,", "regex.NextSpan(pattern, input,")
		src = strings.ReplaceAll(src, "text.ByteSlice(line,", "text.ByteSlice(input,")
	}
	src = strings.Replace(src, "fun markup(raw: String) String {", "fun markup(raw: String) String {\n"+compile, 1)
	if reuse {
		src = reuseMarkupReplacer(tb, src, direct)
	}
	return src
}

// Reuse only the existing immutable replacer, independently from the
// experimental regex APIs. The frozen markup fixture is never edited.
func reuseMarkupReplacer(tb testing.TB, src string, direct bool) string {
	tb.Helper()
	const prefix = "    return text.Replace(text.NewReplacer("
	const suffix = "), s)"
	start := strings.Index(src, prefix)
	if start < 0 {
		tb.Fatal("missing HTML replacer")
	}
	end := strings.Index(src[start:], suffix)
	if end < 0 {
		tb.Fatal("missing HTML replacer end")
	}
	end += start
	rules := src[start+len(prefix) : end]
	// Other generator files call escape(s); preserve that function and
	// replace only this file's internal rendering calls.
	bodyEnd := end + len(suffix)
	close := strings.Index(src[bodyEnd:], "\n}")
	if close < 0 {
		tb.Fatal("missing escape function closing brace")
	}
	close += bodyEnd + len("\n}")
	if direct {
		// Keep the exact same shared replacer and evaluation order, but
		// call its native operation without a Nutria function frame.
		src = src[:close] + strings.ReplaceAll(src[close:], "escape(", "text.Replace(replacer, ")
	} else {
		src = src[:close] + "\n\nfun escapeWith(replacer, s: String) String {\n    return text.Replace(replacer, s)\n}" +
			strings.ReplaceAll(src[close:], "escape(", "escapeWith(replacer, ")
	}
	src = strings.Replace(src, "fun formatInline(line: String, pattern)", "fun formatInline(line: String, pattern, replacer)", 1)
	src = strings.ReplaceAll(src, ", pattern)", ", pattern, replacer)")
	src = strings.Replace(src, "fun markup(raw: String) String {", "fun markup(raw: String) String {\n    let replacer = text.NewReplacer("+rules+")", 1)
	return src
}

func regexSiteFixture(tb testing.TB, n int, mode string) staticSiteFixture {
	f := prepareStaticSiteByteLen(tb, n)
	staticSiteWrite(tb, filepath.Dir(f.entry), "markup.nutria", []byte(regexMarkupVariant(tb, mode)))
	return f
}

// Do not install the experimental module factories here: the recommended
// reuse overlay must run using only the existing regular native APIs.
func TestRegexScanReuseExistingAPI(t *testing.T) {
	for _, tc := range staticSiteCases {
		t.Run(fmt.Sprintf("%d/%s", tc.posts, tc.mode), func(t *testing.T) {
			var baselineSteps int
			for _, mode := range []string{inlineReuse, inlineReuseDirect} {
				f := regexSiteFixture(t, tc.posts, mode)
				var out bytes.Buffer
				steps, err := f.measured(&out, tc.mode)
				if err != nil {
					t.Fatalf("%s: %v", mode, err)
				}
				checkStaticSiteDigest(t, tc, out.Bytes())
				// A fixed workload expectation, not the measured step count.
				if tc.defaultRequired || tc.posts == 50 && tc.mode == "tar" {
					var defaultOut bytes.Buffer
					if err := f.run(&defaultOut, tc.mode, 0); err != nil || !bytes.Equal(out.Bytes(), defaultOut.Bytes()) {
						t.Fatalf("%s must fit the default budget: %v", mode, err)
					}
				}
				if mode == inlineReuse {
					baselineSteps = steps
				} else if steps > baselineSteps {
					t.Fatalf("direct replacement must not increase steps: %d vs %d", steps, baselineSteps)
				}
				t.Logf("posts=%d mode=%s variant=%s steps=%d", tc.posts, tc.mode, mode, steps)
			}
		})
	}
}

func TestRegexScanSiteParity(t *testing.T) {
	installRegexScan(t)
	for _, tc := range staticSiteCases {
		t.Run(fmt.Sprintf("%d/%s", tc.posts, tc.mode), func(t *testing.T) {
			for _, mode := range []string{inlineBaseline, inlineHoisted, inlineSpans, inlineNarrow, inlineCompact, inlineCursor, inlineReuse, inlineReuseDirect, inlineReuseCompact, inlineReuseCursor} {
				f := regexSiteFixture(t, tc.posts, mode)
				var out bytes.Buffer
				steps, err := f.measured(&out, tc.mode)
				if err != nil {
					if mode == inlineSpans && staticSiteStepLimit(err) && tc.posts == 200 {
						t.Logf("%s hard step limit reached at %d posts", mode, tc.posts)
						continue
					}
					t.Fatalf("%s: %v", mode, err)
				}
				checkStaticSiteDigest(t, tc, out.Bytes())
				t.Logf("posts=%d mode=%s variant=%s steps=%d bytes=%d", tc.posts, tc.mode, mode, steps, out.Len())
				var exact bytes.Buffer
				if err := f.run(&exact, tc.mode, steps); err != nil || !bytes.Equal(out.Bytes(), exact.Bytes()) {
					t.Fatalf("%s exact budget: %v", mode, err)
				}
				exact.Reset()
				if err := f.run(&exact, tc.mode, steps-1); !staticSiteStepLimit(err) {
					t.Fatalf("%s one less: %v", mode, err)
				}
			}
		})
	}
}
func BenchmarkRegexScanSite(b *testing.B) {
	installRegexScan(b)
	for _, tc := range staticSiteCases {
		if tc.mode != "tar" || tc.posts != 7 && tc.posts != 25 && tc.posts != 200 {
			continue
		}
		b.Run(fmt.Sprint(tc.posts), func(b *testing.B) {
			for _, mode := range []string{inlineBaseline, inlineHoisted, inlineSpans, inlineNarrow, inlineCompact, inlineCursor, inlineReuse, inlineReuseDirect, inlineReuseCompact, inlineReuseCursor} {
				b.Run(mode, func(b *testing.B) {
					if mode == inlineSpans && tc.posts == 200 {
						b.Skip("hard limit exceeded")
					}
					candidate := tc
					candidate.defaultRequired = false
					benchStaticSiteFixture(b, candidate, regexSiteFixture(b, tc.posts, mode))
				})
			}
		})
	}
}

// Equal byte lengths, independent expected HTML; 60 matches fit the proposed
// 64 maximum, mixed UTF-8 demonstrates byte-safe gap and capture extraction.
func BenchmarkRegexScanLineDensity(b *testing.B) {
	installRegexScan(b)
	const denseUnit = "**é** "
	const prefix = "水🙂 "
	dense := prefix + strings.Repeat(denseUnit, 60)
	denseWant := prefix + strings.Repeat("<strong>é</strong> ", 60)
	sparse := prefix + denseUnit + strings.Repeat("x", len(dense)-len(prefix)-len(denseUnit))
	sparseWant := prefix + "<strong>é</strong> " + strings.Repeat("x", len(dense)-len(prefix)-len(denseUnit))
	plain := prefix + strings.Repeat("x", len(dense)-len(prefix))
	for _, tc := range []struct{ name, input, want string }{
		{"Dense", dense, denseWant}, {"Sparse", sparse, sparseWant}, {"NoMatch", plain, plain},
	} {
		if len(tc.input) != len(dense) {
			b.Fatal("byte length mismatch")
		}
		b.Run(tc.name, func(b *testing.B) {
			for _, mode := range []string{inlineBaseline, inlineHoisted, inlineSpans, inlineNarrow, inlineCompact, inlineCursor, inlineReuse, inlineReuseDirect, inlineReuseCompact, inlineReuseCursor} {
				b.Run(mode, func(b *testing.B) {
					program := regexMarkupVariant(b, mode) + "\nfun Work(s: String) String { return markup(s) }\n"
					run, m := benchRunnerWithMachine(b, program)
					want := "<p>" + tc.want + "</p>"
					got := run(tc.input)
					if got != want {
						b.Fatalf("got %q, want %q", got, want)
					}
					steps := m.steps
					b.ReportAllocs()
					b.SetBytes(int64(len(tc.input)))
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						got = run(tc.input)
					}
					b.StopTimer()
					if got != want {
						b.Fatal("output mismatch")
					}
					b.ReportMetric(float64(steps), "steps/op")
				})
			}
		})
	}
}
