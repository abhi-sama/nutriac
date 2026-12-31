// Command checkbinaries measures the gzip payload of release executables,
// excluding archive headers, examples, and docs.
package main

import (
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	maxGrowthBasisPoints            = 840
	acceleratedMaxGrowthBasisPoints = 970
)

var targets = []string{"darwin-amd64", "darwin-arm64", "linux-amd64", "linux-arm64"}

type byteCounter int64

func (n *byteCounter) Write(p []byte) (int, error) {
	*n += byteCounter(len(p))
	return len(p), nil
}

func compressedBytes(r io.Reader) (int64, error) {
	var n byteCounter
	zw, err := gzip.NewWriterLevel(&n, gzip.BestCompression)
	if err != nil {
		return 0, err
	}
	// Use Go's deterministic gzip stream, with no filename or timestamp.
	if _, err := io.Copy(zw, r); err != nil {
		_ = zw.Close()
		return 0, err
	}
	if err := zw.Close(); err != nil {
		return 0, err
	}
	return int64(n), nil
}

func measureFile(path string) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return 0, fmt.Errorf("%s is not a nonempty regular binary", path)
	}
	return compressedBytes(f)
}

func validatedBaseline(r io.Reader) (map[string]int64, error) {
	d := json.NewDecoder(r)
	head, err := d.Token()
	if err != nil || head != json.Delim('{') {
		return nil, fmt.Errorf("size baseline must be a JSON object")
	}
	values := make(map[string]int64, len(targets))
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return nil, err
		}
		target, ok := key.(string)
		if !ok || !validTarget(target) {
			return nil, fmt.Errorf("unknown baseline target %v", key)
		}
		if _, exists := values[target]; exists {
			return nil, fmt.Errorf("duplicate baseline target %s", target)
		}
		var n int64
		if err := d.Decode(&n); err != nil || n <= 0 || n > 100<<20 {
			return nil, fmt.Errorf("invalid baseline byte count for %s", target)
		}
		values[target] = n
	}
	if tail, err := d.Token(); err != nil || tail != json.Delim('}') {
		return nil, fmt.Errorf("malformed size baseline")
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("unexpected data after size baseline")
	}
	for _, target := range targets {
		if _, ok := values[target]; !ok {
			return nil, fmt.Errorf("missing baseline for %s", target)
		}
	}
	return values, nil
}

func validTarget(s string) bool {
	for _, target := range targets {
		if target == s {
			return true
		}
	}
	return false
}

// Basis points keep the fractional percentage exact and round down to whole bytes.
// validatedBaseline bounds base to 100 MiB, so this multiplication fits int64.
func budget(base, basisPoints int64) int64 { return base * (10_000 + basisPoints) / 10_000 }

// A separate filename namespace prevents checking the wrong edition by accident.
func profile(accelerated bool) (prefix string, basisPoints int64) {
	if accelerated {
		return "nutria-accelerated-", acceleratedMaxGrowthBasisPoints
	}
	return "nutria-", maxGrowthBasisPoints
}

func check(dir string, baseline map[string]int64, out io.Writer, accelerated bool) error {
	prefix, basisPoints := profile(accelerated)
	fmt.Fprintln(out, "| Target | Baseline gzip bytes | Build gzip bytes | Change | Limit | Result |")
	fmt.Fprintln(out, "|---|---:|---:|---:|---:|---|")
	var over []string
	for _, target := range targets {
		n, err := measureFile(filepath.Join(dir, prefix+target))
		if err != nil {
			return err
		}
		base := baseline[target]
		limit := budget(base, basisPoints)
		result := "PASS"
		if n > limit {
			result = "FAIL"
			over = append(over, target)
		}
		fmt.Fprintf(out, "| %s | %d | %d | %+.2f%% | %d | %s |\n",
			target, base, n, float64(n-base)/float64(base)*100, limit, result)
	}
	if len(over) > 0 {
		return fmt.Errorf("release binary budget exceeded (%v); check toolchain/linker flags before considering a baseline update", over)
	}
	return nil
}

func run(args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("checkbinaries", flag.ContinueOnError)
	flags.SetOutput(errOut)
	baselinePath := flags.String("baseline", "scripts/release-size-baseline.json", "reviewed compressed-byte baseline")
	accelerated := flags.Bool("accelerated", false, "check separately named accelerated binaries against the 9.7% limit")
	printBaseline := flags.Bool("print-baseline", false, "print measurements; does not enforce or update a baseline")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("usage: checkbinaries [-baseline file] [-accelerated] [-print-baseline] BINARY_DIRECTORY")
	}
	dir := flags.Arg(0)
	if *printBaseline {
		prefix, _ := profile(*accelerated)
		measured := make(map[string]int64, len(targets))
		for _, target := range targets {
			n, err := measureFile(filepath.Join(dir, prefix+target))
			if err != nil {
				return err
			}
			measured[target] = n
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(measured)
	}
	f, err := os.Open(*baselinePath)
	if err != nil {
		return err
	}
	defer f.Close()
	baseline, err := validatedBaseline(f)
	if err != nil {
		return err
	}
	return check(dir, baseline, out, *accelerated)
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "checkbinaries:", err)
		os.Exit(1)
	}
}
