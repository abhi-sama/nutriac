package nutria_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	nutria "github.com/nutria-lang/nutriac"
	"github.com/nutria-lang/nutriac/compiler"
)

func TestEmbeddedWordFrequency(t *testing.T) {
	example := "examples/text_word_frequency"
	src, err := os.ReadFile(filepath.Join(example, "main.nutria"))
	if err != nil {
		t.Fatal(err)
	}
	excerpt, err := os.ReadFile(filepath.Join(example, "excerpt.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var native, embedded bytes.Buffer
	if err := compiler.Run(filepath.Join(example, "main.nutria"), &native); err != nil {
		t.Fatal(err)
	}
	withCWD(t, t.TempDir())
	put(t, "excerpt.txt", "ambient ambient ambient")
	put(t, "other.nutria", "not Nutria source")
	run := nutria.RunOptions{
		Source: string(src), Stdout: &embedded,
		ReadFS: fstest.MapFS{"excerpt.txt": {Data: excerpt}},
	}
	if err := nutria.Run(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	want := "of 3\nwas 2\nabout 1\nage 1\nan 1\nbienvenu 1\nbishop 1\ncharles 1\nd 1\nfive 1\n"
	if embedded.String() != want || embedded.String() != native.String() {
		t.Fatalf("embedded = %q; native = %q; want %q", embedded.String(), native.String(), want)
	}
	embedded.Reset()
	run.ReadFS = nil
	checkError(t, run, "did not grant filesystem read access")
	run.ReadFS = fstest.MapFS{}
	checkError(t, run, "file not found")
	if embedded.Len() != 0 {
		t.Fatalf("denied run wrote output: %q", embedded.String())
	}
}

func TestEmbeddedImportsDoNotUseDataOrHost(t *testing.T) {
	withCWD(t, t.TempDir())
	if err := os.Mkdir("helper", 0700); err != nil {
		t.Fatal(err)
	}
	helper := "pkg helper\nfun Value() { ret 42 }"
	put(t, "helper/helper.nutria", helper)
	checkError(t, nutria.RunOptions{
		Source: "pkg main\nimport helper\nfun Main() { Println(helper.Value()) }",
		ReadFS: fstest.MapFS{"helper/helper.nutria": {Data: []byte(helper)}},
	}, "embedded runs accept only standard-library imports")
}

type newFiles map[string]string

func (f newFiles) CreateFile(ctx context.Context, name, contents string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, exists := f[name]; exists {
		return fs.ErrExist
	}
	f[name] = contents
	return nil
}

func TestEmbeddedCreateOnly(t *testing.T) {
	f := newFiles{"existing.txt": "preserved"}
	var stdout bytes.Buffer
	run := nutria.RunOptions{Stdout: &stdout, CreateFS: f, Source: `pkg main
import (io/text, core/result)
fun Main() {
    Println(result.Ok(text.TryCreate("new.txt", "hello")))
    Println(result.Code(text.TryCreate("existing.txt", "replacement")))
    Println(result.Code(text.TryCreate("new.txt", "replacement")))
}`}
	if err := nutria.Run(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "true\nalready_exists\nalready_exists\n" ||
		f["existing.txt"] != "preserved" || f["new.txt"] != "hello" || len(f) != 2 {
		t.Fatalf("output %q, files %v", stdout.String(), f)
	}
	run.Source = "pkg main\nimport io/text\nfun Main() { Println(text.Load(\"new.txt\")) }"
	checkError(t, run, "did not grant filesystem read access")
	run.ReadFS = fstest.MapFS{}
	checkError(t, run, "file not found")
	run.Source = "pkg main\nimport io/text\nfun Main() { text.TryCreate(\"../new.txt\", \"untouched\") }"
	checkError(t, run, "must not contain")
	run.Source = "pkg main\nimport io/text\nfun Main() { text.TryCreate(\"new.txt\", \"no\") }"
	run.CreateFS = nil
	checkError(t, run, "did not grant filesystem create access")
	run.CreateFS = f
	run.Source = "pkg main\nimport io/text\nfun Main() { for i := 1..129 { let _ = text.TryCreate(\"new.txt\", \"no\") } }"
	checkError(t, run, "create attempt limit exceeded")
}

func TestEmbeddedJSONAndFileStreams(t *testing.T) {
	var out bytes.Buffer
	run := nutria.RunOptions{Stdout: &out, ReadFS: fstest.MapFS{
		"data.json": {Data: []byte(`{"x": 7}`)},
		"rows.txt":  {Data: []byte("first\nlast")},
	}, Source: `pkg main
import (enc/json, io/text, core/result)
fun Main() {
    Println(json.Load("data.json")["x"])
    Println(result.Value(json.TryLoad("data.json"))["x"])
    Println(result.Ok(text.TryLoad("rows.txt")))
    for line := text.Lines("rows.txt") { Println(line) }
    for row := text.TryLines("rows.txt") {
        match row {
            ok(line) { Println(line) }
            err(code, _) { Println(code) }
        }
    }
}`}
	if err := nutria.Run(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	if out.String() != "7\n7\ntrue\nfirst\nlast\nfirst\nlast\n" {
		t.Fatalf("out %q", out.String())
	}
	out.Reset()
	run.ReadFS = nil
	checkError(t, run, "did not grant filesystem read access")
	if out.Len() != 0 {
		t.Fatal(out.String())
	}
}

func TestEmbeddedInvalidInputs(t *testing.T) {
	checkError(t, nutria.RunOptions{Source: strings.Repeat(" ", 1<<20+1)}, "source exceeds")
	checkError(t, nutria.RunOptions{Source: "pkg main\nfun Main(x) {}"}, "Main must take no arguments")
	checkError(t, nutria.RunOptions{Source: "pkg main\nimport io/text\nfun Main() { text.Load(\"../outside\") }"}, "must not contain")
	checkError(t, nutria.RunOptions{Source: "pkg main\nimport os/env\nfun Main() { env.Lookup(\"HOME\") }"}, "environment access is unavailable")
	checkError(t, nutria.RunOptions{Source: "pkg main\nimport random\nfun Main() { random.SystemSeed() }"}, "not available in embedded runs")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := nutria.Run(ctx, nutria.RunOptions{Source: "pkg main\nfun Main() {}"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func checkError(t *testing.T, options nutria.RunOptions, want string) {
	t.Helper()
	if err := nutria.Run(context.Background(), options); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v; want %q", err, want)
	}
}

func withCWD(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Error(err)
		}
	})
}
func put(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

type brokenFS struct {
	fstest.MapFS
	opened, closed int
}
type brokenFile struct {
	fs.File
	store *brokenFS
}

func (b *brokenFS) Open(n string) (fs.File, error) {
	f, err := b.MapFS.Open(n)
	if err != nil {
		return nil, err
	}
	b.opened++
	return &brokenFile{File: f, store: b}, nil
}
func (f *brokenFile) Read(p []byte) (int, error) {
	n, err := f.File.Read(p)
	if err == io.EOF {
		err = errors.New("host read failed")
	}
	return n, err
}
func (f *brokenFile) Close() error { f.store.closed++; return f.File.Close() }

func TestEmbeddedStreamFailureAndEarlyExit(t *testing.T) {
	store := &brokenFS{MapFS: fstest.MapFS{"rows.txt": {Data: []byte("first\n")}}}
	var out bytes.Buffer
	run := nutria.RunOptions{Stdout: &out, ReadFS: store, Source: `pkg main
import io/text
fun Main() {
    for row := text.TryLines("rows.txt") {
        match row {
            ok(line) { Println(line) }
            err(code, _) { Println(code) }
        }
    }
    for line := text.Lines("rows.txt") { Println(line); break }
}`}
	if err := nutria.Run(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	if out.String() != "first\nio_error\nfirst\n" || store.opened != 2 || store.closed != 2 {
		t.Fatalf("out %q; opened %d, closed %d", out.String(), store.opened, store.closed)
	}
}

type cancellingWriter struct {
	out    bytes.Buffer
	cancel context.CancelFunc
}

func (w *cancellingWriter) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	w.cancel()
	return n, err
}
func TestEmbeddedCancellationDuringExecution(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &cancellingWriter{cancel: cancel}
	err := nutria.Run(ctx, nutria.RunOptions{
		Source: `pkg main
fun Main() {
    Println("first")
    Println("second")
}`,
		Stdout: w,
	})
	if !errors.Is(err, context.Canceled) || w.out.String() != "first" {
		t.Fatalf("out=%q error=%v", w.out.String(), err)
	}
}
