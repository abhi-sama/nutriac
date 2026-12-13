// This demo models an internal file-only job without using network or disk.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"slices"
	"testing/fstest"

	nutria "github.com/nutria-lang/nutriac"
)

const summaryScript = `pkg main
import (os/cli, io/text, enc/json)
fun Main() {
    let input = text.Load(cli.Args()[0])
    let report = json.Dumps({"characters": Len(input)})
    match text.TryCreate("summary.json", report) {
        ok(_) {}
        err(_, message) { cli.Fail(message) }
    }
}
`

// attemptStorage is a trusted in-memory adapter, one per attempt. The map is
// both the store and the inventory; contents are never exposed to the script
// as inputs. This demo calls the adapter synchronously from one run.
type attemptStorage struct {
	files map[string]string
	bytes int
	// afterPublish is a host-only hook for the deterministic cancellation demo.
	afterPublish func()
}

const maxOutputBytes = 1 << 20

func (s *attemptStorage) CreateFile(ctx context.Context, name, contents string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, exists := s.files[name]; exists {
		return fs.ErrExist
	}
	if len(contents) > maxOutputBytes-s.bytes {
		return errors.New("attempt output quota exceeded")
	}
	s.files[name] = contents
	s.bytes += len(contents)
	if s.afterPublish != nil {
		s.afterPublish()
	}
	return nil
}

type attemptResult struct {
	err   error
	files map[string]string
}

type fileJob struct {
	inputs  fs.FS
	results []attemptResult // Position + 1 is the host-assigned attempt ID.
}

// The profile is fixed by Go. Agent submissions provide source and arguments,
// never a filesystem or network grant. Each call receives fresh output storage.
func (job *fileJob) attempt(ctx context.Context, source string, args []string, afterPublish func()) int {
	storage := &attemptStorage{files: make(map[string]string), afterPublish: afterPublish}
	err := nutria.Run(ctx, nutria.RunOptions{
		Source: source, Args: args, ReadFS: job.inputs, CreateFS: storage,
	})
	job.results = append(job.results, attemptResult{err: err, files: storage.files})
	return len(job.results)
}

func describe(err error) string {
	var diagnostic *nutria.Diagnostic
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline exceeded"
	case errors.As(err, &diagnostic):
		return fmt.Sprintf("[%s] %s", diagnostic.Code, diagnostic)
	default:
		return fmt.Sprintf("host error: %v", err)
	}
}

func main() {
	job := &fileJob{inputs: fstest.MapFS{"input.txt": {Data: []byte("Nutria")}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	args := []string{"input.txt"}
	job.attempt(ctx, summaryScript, args, cancel)
	job.attempt(context.Background(), summaryScript, args, nil)
	if !errors.Is(job.results[0].err, context.Canceled) || job.results[1].err != nil {
		log.Fatalf("unexpected results: %v / %v", job.results[0].err, job.results[1].err)
	}
	for i, result := range job.results {
		fmt.Printf("attempt %d: %s\n", i+1, describe(result.err))
		var paths []string
		for path := range result.files {
			paths = append(paths, path)
		}
		slices.Sort(paths)
		for _, path := range paths {
			fmt.Printf("  %s: %s\n", path, result.files[path])
		}
	}
}
