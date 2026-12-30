// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

//go:build darwin || linux

package compiler

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

var staticSiteSources = []string{"archive.nutria", "main.nutria", "markup.nutria", "pages.nutria", "about.md", "site.json", "style.css"}

const staticSiteFixtureSHA = "537c2b0a77c9901895bb3bd868950045ec8ef36f0fdb17f52c3ebe3be32c90eb"

var staticSiteInputSHAs = map[int]string{
	7:   "a8af1e97e25406757e31e4d12d7937bed9cd88e40c82a9ecc609e0bd08d15bd1",
	25:  "8380f463ccc50a9153a379a8d0695d3fdefce53b04693328f9156b7c9455559e",
	50:  "fd04a95a1e86e9ca6226053fe852caab51ef9352659ecb0774c0b91df9a922e7",
	100: "8eb3539594e4730c7b38a6199005bc75bf7147434a743728d9b537fe6a29e16c",
	200: "a754a5b948d6c2a3708a4963fee03f9b63bff88f94cf90eb7e4c34816237c9f5",
}

type staticSiteCase struct {
	posts int
	mode  string
	sha   string
	// Small successful cases are expected to stay within the default limit.
	// Larger cases are measured, not required to hit or exceed the old limit.
	defaultRequired bool
}

var staticSiteCases = []staticSiteCase{
	{7, "tar", "bc49723d272bd53cf18573d8a6785f0ffc280398f7f02af87aabdb0d98b48f1d", true},
	{7, "book", "2aa3666644d8653ff300778b50d41c518ec81099a3d4e0bdbee65ac2509dcbef", true},
	{25, "tar", "483be8180c633e3be0c31f6c92b4133ca3d0f84363d3885520efa33d1b0dd7e5", true},
	{50, "tar", "6842bb93f5b7154f80c220dbf1d8c71bfe2733dd49fdabfccc3f77b6d009fc51", false},
	{100, "tar", "b95727b89c801017cef4cde9236d864017852f77e72e0430e38ff30f066f0757", false},
	{200, "tar", "61ad0891e1297b8036f1f5efedf6160c069e455a12305a4d842a7bc24ba3c41e", false},
}

type staticSitePost struct {
	Path  string `json:"path"`
	Slug  string `json:"slug"`
	Cover int    `json:"cover"`
	Draft bool   `json:"draft"`
}

type staticSiteManifest struct {
	Posts []staticSitePost `json:"posts"`
}

type staticSiteFixture struct {
	entry  string
	grants []string
}

func staticSiteRead(tb testing.TB, name string) []byte {
	tb.Helper()
	data, err := os.ReadFile(filepath.Join(benchmarkFixtureDir, "static_site", name))
	if err != nil {
		tb.Fatal(err)
	}
	return data
}

func staticSiteWrite(tb testing.TB, root, name string, data []byte) {
	tb.Helper()
	dst := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0600); err != nil {
		tb.Fatal(err)
	}
}

// The digest binds path and byte length as well as contents. Materialize only
// the pinned files; no extra source file or private example can affect a run.
func prepareStaticSite(tb testing.TB, count int) staticSiteFixture {
	tb.Helper()
	root := tb.TempDir()
	inputHash := sha256.New()
	materialized := sha256.New()
	bind := func(name string, data []byte) {
		fmt.Fprintf(materialized, "%s\x00%d\x00", name, len(data))
		materialized.Write(data)
	}
	write := func(name string, data []byte) {
		bind(name, data)
		staticSiteWrite(tb, root, name, data)
	}
	hash := func(name string) []byte {
		data := staticSiteRead(tb, name)
		fmt.Fprintf(inputHash, "%s\x00%d\x00", name, len(data))
		inputHash.Write(data)
		return data
	}
	for _, name := range staticSiteSources {
		write(name, hash(name))
	}
	templates := make([][]byte, 7)
	for i := range templates {
		templates[i] = hash(fmt.Sprintf("content/story-%02d.md", i+1))
	}
	draft := hash("content/draft.md")
	if got := fmt.Sprintf("%x", inputHash.Sum(nil)); got != staticSiteFixtureSHA {
		tb.Fatalf("static-site v1 source/content changed: %s", got)
	}
	manifest := staticSiteManifest{Posts: make([]staticSitePost, 0, count+1)}
	grants := []string{"manifest.json", "style.css", "about.md", "site.json"}
	for i := 0; i < count; i++ {
		slug := fmt.Sprintf("item-%03d", i+1)
		name := "content/" + slug + ".md"
		write(name, templates[i%len(templates)])
		manifest.Posts = append(manifest.Posts, staticSitePost{name, slug, i % 7, false})
		grants = append(grants, name)
	}
	write("content/draft.md", draft)
	manifest.Posts = append(manifest.Posts, staticSitePost{"content/draft.md", "draft", 0, true})
	grants = append(grants, "content/draft.md")
	data, err := json.Marshal(manifest)
	if err != nil {
		tb.Fatal(err)
	}
	write("manifest.json", data)
	grantsJSON, err := json.Marshal(grants)
	if err != nil {
		tb.Fatal(err)
	}
	bind("@grants", grantsJSON)
	if got := fmt.Sprintf("%x", materialized.Sum(nil)); got != staticSiteInputSHAs[count] {
		tb.Fatalf("materialized static-site fixture %d changed: %s", count, got)
	}
	return staticSiteFixture{filepath.Join(root, "main.nutria"), grants}
}

func (f staticSiteFixture) run(out io.Writer, mode string, limit int) error {
	return RunWithOptions(f.entry, out, RunOptions{
		Args: []string{mode}, AllowRead: f.grants, MaxSteps: limit,
	})
}

// Read the internal counter once outside timing; the public API is the timed
// entry point. A test checks that exactly this budget succeeds and one less
// fails, so an internal setup difference cannot silently misreport cost.
func (f staticSiteFixture) measured(out io.Writer, mode string) (steps int, err error) {
	m := &machine{
		readGrants: make(map[string]struct{}, len(f.grants)),
		scriptArgs: []string{mode}, stepBudgetDelta: MaxRunSteps - DefaultRunSteps,
	}
	for _, name := range f.grants {
		m.readGrants[name] = struct{}{}
	}
	defer func() { steps = m.steps }()
	defer m.captureDiagnostic(&err)
	entry := m.prepare(f.entry, out, false)
	m.call(entry, entry.decl.Name.At, nil)
	return
}

func staticSiteStepLimit(err error) bool {
	var d *token.Diagnostic
	return errors.As(err, &d) && d.Code == token.StepLimit
}

var staticSiteLinks = regexp.MustCompile(`(?:href|src)="([^"]+)"`)
var staticSiteIDs = regexp.MustCompile(`<section id="([^"]+)"`)

func staticSiteExpectedFiles(n int) map[string]bool {
	names := map[string]bool{
		"style.css": true, "mark.svg": true, "index.html": true, "about.html": true,
		"archive.html": true, "feed.xml": true, "sitemap.xml": true,
		"topic-alpha.html": true, "topic-beta.html": true, "topic-gamma.html": true,
	}
	for i := 0; i < 7; i++ {
		names[fmt.Sprintf("cover-%d.svg", i)] = true
	}
	for i := 1; i <= n; i++ {
		names[fmt.Sprintf("post-item-%03d.html", i)] = true
	}
	return names
}

func checkStaticSiteDigest(tb testing.TB, tc staticSiteCase, data []byte) {
	tb.Helper()
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if digest != tc.sha {
		tb.Fatalf("%d/%s output changed: %s", tc.posts, tc.mode, digest)
	}
}

func allZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}

func checkStaticSiteXML(tb testing.TB, raw []byte, local, space string) {
	tb.Helper()
	var root struct{ XMLName xml.Name }
	if err := xml.Unmarshal(raw, &root); err != nil {
		tb.Fatal(err)
	}
	if root.XMLName != (xml.Name{Space: space, Local: local}) {
		tb.Fatalf("unexpected XML root %v", root.XMLName)
	}
}

func checkStaticSiteTar(tb testing.TB, n int, raw []byte) {
	tb.Helper()
	r := tar.NewReader(bytes.NewReader(raw))
	expected := staticSiteExpectedFiles(n)
	files := make(map[string][]byte, len(expected))
	offset := 0
	for {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			tb.Fatal(err)
		}
		_, duplicate := files[h.Name]
		if !expected[h.Name] || duplicate || h.Typeflag != tar.TypeReg ||
			h.Mode != 0644 || h.Uid != 0 || h.Gid != 0 || h.ModTime.Unix() != 0 || h.Format != tar.FormatUSTAR {
			tb.Fatalf("unexpected header: %+v", h)
		}
		body, err := io.ReadAll(r)
		if err != nil {
			tb.Fatal(err)
		}
		if int64(len(body)) != h.Size || !utf8.Valid(body) || bytes.Contains(body, []byte("DO NOT PUBLISH")) {
			tb.Fatalf("invalid payload %s", h.Name)
		}
		start := offset + 512
		end := start + len(body)
		padded := end + (512-len(body)%512)%512
		if padded > len(raw) || !bytes.Equal(raw[start:end], body) || !allZero(raw[end:padded]) {
			tb.Fatalf("invalid ustar payload alignment: %s", h.Name)
		}
		files[h.Name] = body
		offset = padded
	}
	if len(raw)-offset != 1024 || !allZero(raw[offset:]) || len(files) != len(expected) {
		tb.Fatalf("invalid tar end markers or file count: %d/%d files", len(files), len(expected))
	}
	if n == 7 {
		var golden map[string]string
		if err := json.Unmarshal(staticSiteRead(tb, "golden-tar7.json"), &golden); err != nil {
			tb.Fatal(err)
		}
		if len(golden) != len(files) {
			tb.Fatal("incorrect per-file golden manifest")
		}
		for name, body := range files {
			if got := fmt.Sprintf("%x", sha256.Sum256(body)); got != golden[name] {
				tb.Fatalf("file content differs: %s (%s)", name, got)
			}
		}
	}

	for name, body := range files {
		if strings.HasSuffix(name, ".svg") {
			checkStaticSiteXML(tb, body, "svg", "http://www.w3.org/2000/svg")
		}
		if strings.HasSuffix(name, ".html") {
			for _, m := range staticSiteLinks.FindAllSubmatch(body, -1) {
				link := string(m[1])
				if strings.HasPrefix(link, "https://example.invalid/") {
					continue
				}
				if !expected[link] {
					tb.Fatalf("%s links to absent %q", name, link)
				}
			}
		}
	}
	// An independent semantic oracle supplements the golden digest.
	post := files["post-item-001.html"]
	for _, fragment := range []string{
		"Fixture 1 &amp; &lt;note&gt;", "café, é, آب, 水, 🦫 and &amp; &lt;escaped&gt;",
		"<strong>tag 0</strong>", "<em>note</em>", "<code>x0</code>",
		"<pre><code>let fixture = &quot;&lt;&amp;&quot;", "x=1&amp;y=2",
	} {
		if !bytes.Contains(post, []byte(fragment)) {
			tb.Fatalf("missing markup witness %q", fragment)
		}
	}
	if bytes.Contains(post, []byte("<note>")) {
		tb.Fatal("raw metadata HTML was not escaped")
	}
	var feed struct {
		XMLName xml.Name `xml:"feed"`
		Entries []struct {
			ID    string `xml:"id"`
			Title string `xml:"title"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(files["feed.xml"], &feed); err != nil {
		tb.Fatal(err)
	}
	if feed.XMLName.Space != "http://www.w3.org/2005/Atom" || len(feed.Entries) != n {
		tb.Fatalf("unexpected Atom entries: %d", len(feed.Entries))
	}
	seen := map[string]bool{}
	for _, e := range feed.Entries {
		if !strings.HasPrefix(e.ID, "https://example.invalid/fixture/") {
			tb.Fatalf("bad Atom ID %s", e.ID)
		}
		name := strings.TrimPrefix(e.ID, "https://example.invalid/fixture/")
		if seen[name] || !strings.HasPrefix(name, "post-") || !expected[name] || !strings.Contains(e.Title, "& <note>") {
			tb.Fatalf("invalid Atom entry %+v", e)
		}
		seen[name] = true
	}
	var sitemap struct {
		XMLName xml.Name `xml:"urlset"`
		URLs    []struct {
			Location string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(files["sitemap.xml"], &sitemap); err != nil {
		tb.Fatal(err)
	}
	if sitemap.XMLName.Space != "http://www.sitemaps.org/schemas/sitemap/0.9" || len(sitemap.URLs) != n+6 {
		tb.Fatalf("unexpected sitemap URL count: %d", len(sitemap.URLs))
	}
	seen = map[string]bool{}
	for _, entry := range sitemap.URLs {
		if !strings.HasPrefix(entry.Location, "https://example.invalid/fixture/") {
			tb.Fatalf("wrong sitemap base")
		}
		name := strings.TrimPrefix(entry.Location, "https://example.invalid/fixture/")
		if seen[name] || !strings.HasSuffix(name, ".html") || !expected[name] {
			tb.Fatalf("invalid sitemap URL %s", entry.Location)
		}
		seen[name] = true
	}
}

func checkStaticSiteBook(tb testing.TB, n int, raw []byte) {
	tb.Helper()
	expected := staticSiteExpectedFiles(n)
	ids := map[string]bool{}
	for _, m := range staticSiteIDs.FindAllSubmatch(raw, -1) {
		name := string(m[1])
		if ids[name] || !strings.HasSuffix(name, ".html") || !expected[name] {
			tb.Fatalf("invalid book section %s", name)
		}
		ids[name] = true
	}
	if len(ids) != n+6 || !utf8.Valid(raw) || bytes.Contains(raw, []byte("DO NOT PUBLISH")) {
		tb.Fatal("invalid offline book")
	}
	images := 0
	for _, m := range staticSiteLinks.FindAllSubmatch(raw, -1) {
		link := string(m[1])
		if strings.HasPrefix(link, "https://example.invalid/") {
			continue
		}
		if strings.HasPrefix(link, "data:image/svg+xml,") {
			data, err := url.PathUnescape(strings.TrimPrefix(link, "data:image/svg+xml,"))
			if err != nil {
				tb.Fatal(err)
			}
			checkStaticSiteXML(tb, []byte(data), "svg", "http://www.w3.org/2000/svg")
			images++
		} else if !strings.HasPrefix(link, "#") || !ids[link[1:]] {
			tb.Fatalf("offline link is not self-contained: %s", link)
		}
	}
	if images != n {
		tb.Fatalf("got %d embedded images, want %d", images, n)
	}
}

func TestPinnedStaticSiteWorkload(t *testing.T) {
	for _, tc := range staticSiteCases {
		t.Run(fmt.Sprintf("%d-%s", tc.posts, tc.mode), func(t *testing.T) {
			f := prepareStaticSite(t, tc.posts)
			var out bytes.Buffer
			steps, err := f.measured(&out, tc.mode)
			if err != nil {
				t.Fatal(err)
			}
			checkStaticSiteDigest(t, tc, out.Bytes())
			if tc.mode == "tar" {
				checkStaticSiteTar(t, tc.posts, out.Bytes())
			} else {
				checkStaticSiteBook(t, tc.posts, out.Bytes())
			}
			var public bytes.Buffer
			if err = f.run(&public, tc.mode, steps); err != nil || !bytes.Equal(out.Bytes(), public.Bytes()) {
				t.Fatalf("exact public budget/bytes mismatch: %v", err)
			}
			public.Reset()
			if err = f.run(&public, tc.mode, steps-1); !staticSiteStepLimit(err) {
				t.Fatalf("expected lower budget to fail, got %v", err)
			}
			public.Reset()
			defaultErr := f.run(&public, tc.mode, 0)
			if defaultErr == nil {
				if steps > DefaultRunSteps || !bytes.Equal(out.Bytes(), public.Bytes()) {
					t.Fatal("default run budget or output differs")
				}
			} else if tc.defaultRequired || !staticSiteStepLimit(defaultErr) || steps <= DefaultRunSteps {
				t.Fatalf("unexpected default-budget result: %v", defaultErr)
			}
			t.Logf("posts=%d, mode=%s, steps=%d, bytes=%d, default_success=%v", tc.posts, tc.mode, steps, out.Len(), defaultErr == nil)
		})
	}
}

// Withhold a path that physically exists. The static generator must not
// silently inherit broader read access or publish an incomplete archive.
func TestPinnedStaticSiteReadGrant(t *testing.T) {
	f := prepareStaticSite(t, 7)
	allowed := make([]string, 0, len(f.grants)-1)
	for _, name := range f.grants {
		if name != "content/item-001.md" {
			allowed = append(allowed, name)
		}
	}
	f.grants = allowed
	var out bytes.Buffer
	var d *token.Diagnostic
	if err := f.run(&out, "tar", 0); !errors.As(err, &d) || d.Code != token.FileReadDenied || !d.MissingGrant || out.Len() != 0 {
		t.Fatalf("external read scope not enforced before output: %v (%d bytes)", err, out.Len())
	}
}

func benchRunStaticSite(b *testing.B, tc staticSiteCase) {
	benchStaticSiteFixture(b, tc, prepareStaticSite(b, tc.posts))
}

func benchStaticSiteFixture(b *testing.B, tc staticSiteCase, f staticSiteFixture) {
	var sample bytes.Buffer
	steps, err := f.measured(&sample, tc.mode)
	if err != nil {
		b.Fatal(err)
	}
	checkStaticSiteDigest(b, tc, sample.Bytes())
	if tc.mode == "tar" {
		checkStaticSiteTar(b, tc.posts, sample.Bytes())
	} else {
		checkStaticSiteBook(b, tc.posts, sample.Bytes())
	}
	want := sha256.Sum256(sample.Bytes())
	limit := 0
	if !tc.defaultRequired {
		limit = MaxRunSteps
	}
	// Bound the number of retained buffers and check every invocation
	// outside timing, not only the final result of the benchmark.
	const batch = 4
	var outputs [batch]bytes.Buffer
	for i := range outputs {
		outputs[i].Grow(sample.Len())
	}
	b.ReportAllocs()
	b.SetBytes(int64(sample.Len()))
	b.ResetTimer()
	for i := 0; i < b.N; {
		n := batch
		if remain := b.N - i; remain < n {
			n = remain
		}
		for j := 0; j < n; j++ {
			if err := f.run(&outputs[j], tc.mode, limit); err != nil {
				b.Fatal(err)
			}
		}
		b.StopTimer()
		for j := 0; j < n; j++ {
			if sha256.Sum256(outputs[j].Bytes()) != want {
				b.Fatal("benchmark output mismatch")
			}
			outputs[j].Reset()
		}
		i += n
		if i < b.N {
			b.StartTimer()
		}
	}
	b.ReportMetric(float64(steps), "steps/op")
	b.ReportMetric(float64(sample.Len()), "output_B/op")
	b.ReportMetric(float64(tc.posts), "posts/op")
}

// Kept in the default runner alongside BenchmarkNutria. These are native
// file-backed workloads, not WASM or VM activation claims.
func BenchmarkStaticSite(b *testing.B) {
	for _, tc := range staticSiteCases {
		tc := tc
		mode := "Tar"
		if tc.mode == "book" {
			mode = "Book"
		}
		b.Run(fmt.Sprintf("%s%d", mode, tc.posts), func(b *testing.B) { benchRunStaticSite(b, tc) })
	}
}

// Opt-in process-level evidence uses the exact same materialized inputs and
// CLI grants. Unlike Go B/op, maximum RSS includes startup, runtime and IO.
func TestStaticSiteCLIResources(t *testing.T) {
	if os.Getenv("NUTRIA_STATIC_SITE_CLI_RESOURCES") != "1" {
		t.Skip("use scripts/bench-static-site-resources.sh")
	}
	bin := os.Getenv("NUTRIA_BENCH_BIN")
	if bin == "" {
		t.Fatal("missing benchmark binary")
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("resource sample supports macOS/Linux")
	}
	for _, tc := range staticSiteCases {
		t.Run(fmt.Sprintf("%d-%s", tc.posts, tc.mode), func(t *testing.T) {
			f := prepareStaticSite(t, tc.posts)
			var policy struct {
				Version int `json:"version"`
				FS      struct {
					Read []string `json:"read"`
				} `json:"fs"`
			}
			policy.Version = 1
			policy.FS.Read = f.grants
			raw, err := json.Marshal(policy)
			if err != nil {
				t.Fatal(err)
			}
			root := filepath.Dir(f.entry)
			staticSiteWrite(t, root, "caps.json", raw)
			args := []string{bin, "--caps=" + filepath.Join(root, "caps.json")}
			if !tc.defaultRequired {
				args = append(args, "--max-steps=10000000")
			}
			args = append(args, f.entry, tc.mode)
			if runtime.GOOS == "darwin" {
				args = append([]string{"-l"}, args...)
			} else {
				args = append([]string{"-f", "nutria_max_rss_kib=%M"}, args...)
			}
			for sample := 0; sample < 5; sample++ {
				cmd := exec.Command("/usr/bin/time", args...)
				var out, diag bytes.Buffer
				cmd.Stdout, cmd.Stderr = &out, &diag
				start := time.Now()
				if err = cmd.Run(); err != nil {
					t.Fatalf("CLI failed: %v: %s", err, diag.String())
				}
				elapsed := time.Since(start)
				checkStaticSiteDigest(t, tc, out.Bytes())
				var rss uint64
				for _, line := range strings.Split(diag.String(), "\n") {
					if runtime.GOOS == "darwin" && strings.Contains(line, "maximum resident set size") {
						fields := strings.Fields(line)
						rss, err = strconv.ParseUint(fields[0], 10, 64)
						if err != nil {
							t.Fatal(err)
						}
					} else if runtime.GOOS == "linux" && strings.HasPrefix(line, "nutria_max_rss_kib=") {
						rss, err = strconv.ParseUint(strings.TrimPrefix(line, "nutria_max_rss_kib="), 10, 64)
						if err != nil {
							t.Fatal(err)
						}
						rss *= 1024
					}
				}
				if rss == 0 {
					t.Fatalf("missing RSS measurement: %s", diag.String())
				}
				t.Logf("sample=%d posts=%d mode=%s wall_ns=%d peak_rss_bytes=%d output_bytes=%d", sample+1, tc.posts, tc.mode, elapsed.Nanoseconds(), rss, out.Len())
			}
		})
	}
}
