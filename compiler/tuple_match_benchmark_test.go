package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Keep the original enum state machine as the reference. Only Step differs;
// both forms share the example's state setup and the same timed workload.
const nestedEnumFSMStep = `Job::Step(self, event: Event) Tuple {
    let n = self.attempt
    match self.phase {
        case Phase.Queued {
            if event == Event.Start {
                ret move(Phase.Running, 1)
            }
            if event == Event.Cancel {
                ret move(Phase.Cancelled, n)
            }
        }
        case Phase.Running {
            if event == Event.Fail {
                if n < 3 {
                    ret move(Phase.Waiting, n)
                }
                ret move(Phase.Failed, n)
            }
            if event == Event.Succeed {
                ret move(Phase.Succeeded, n)
            }
            if event == Event.Cancel {
                ret move(Phase.Cancelled, n)
            }
        }
        case Phase.Waiting {
            if event == Event.Retry {
                ret move(Phase.Running, n + 1)
            }
            if event == Event.Cancel {
                ret move(Phase.Cancelled, n)
            }
        }
        case Phase.Succeeded { ret (self, false) }
        case Phase.Failed { ret (self, false) }
        case Phase.Cancelled { ret (self, false) }
    }
    ret (self, false)
}
`

const enumFSMWorkload = `
fun Work() Int {
    let states = States()
    let events = [Event.Start, Event.Retry, Event.Fail, Event.Succeed, Event.Cancel]
    let checksum = 0
    for pass := 0..<40 {
        for state := states {
            for event := events {
                let (next, accepted) = state.Step(event)
                checksum += next.attempt
                if accepted { checksum += 1 }
            }
        }
    }
    ret checksum
}
`

func enumFSMBenchmarkSources(b *testing.B) (nested, tupleMatch string) {
	b.Helper()
	raw, err := os.ReadFile(filepath.Join(benchmarkFixtureDir, "enum_state_machine", "main.nutria"))
	if err != nil {
		b.Fatal(err)
	}
	src := string(raw)
	before, after, found := strings.Cut(src, "Job::Step(")
	if !found {
		b.Fatal("state-machine example is missing Job::Step")
	}
	_, rest, found := strings.Cut(after, "\nfun RunEvents")
	if !found {
		b.Fatal("state-machine example is missing RunEvents")
	}
	return before + nestedEnumFSMStep + "\nfun RunEvents" + rest + enumFSMWorkload, src + enumFSMWorkload
}

func BenchmarkTupleMatchStateMachine(b *testing.B) {
	nested, tupleMatch := enumFSMBenchmarkSources(b)
	b.Run("Nested", func(b *testing.B) { benchmarkEnumFSM(b, nested) })
	b.Run("TupleMatch", func(b *testing.B) { benchmarkEnumFSM(b, tupleMatch) })
}
