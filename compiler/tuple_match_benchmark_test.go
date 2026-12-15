package compiler

import (
	"os"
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
                ret (Job { phase: Phase.Running, attempt: 1 }, true)
            }
            if event == Event.Cancel {
                ret (Job { phase: Phase.Cancelled, attempt: n }, true)
            }
        }
        case Phase.Running {
            if event == Event.Fail {
                if n < 3 {
                    ret (Job { phase: Phase.Waiting, attempt: n }, true)
                }
                ret (Job { phase: Phase.Failed, attempt: n }, true)
            }
            if event == Event.Succeed {
                ret (Job { phase: Phase.Succeeded, attempt: n }, true)
            }
            if event == Event.Cancel {
                ret (Job { phase: Phase.Cancelled, attempt: n }, true)
            }
        }
        case Phase.Waiting {
            if event == Event.Retry {
                ret (Job { phase: Phase.Running, attempt: n + 1 }, true)
            }
            if event == Event.Cancel {
                ret (Job { phase: Phase.Cancelled, attempt: n }, true)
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
	raw, err := os.ReadFile("../examples/enum_state_machine/main.nutria")
	if err != nil {
		b.Fatal(err)
	}
	src := string(raw)
	before, after, found := strings.Cut(src, "Job::Step(")
	if !found {
		b.Fatal("state-machine example is missing Job::Step")
	}
	_, rest, found := strings.Cut(after, "\nfun StepFromText")
	if !found {
		b.Fatal("state-machine example is missing StepFromText")
	}
	return before + nestedEnumFSMStep + "\nfun StepFromText" + rest + enumFSMWorkload, src + enumFSMWorkload
}

func BenchmarkTupleMatchStateMachine(b *testing.B) {
	nested, tupleMatch := enumFSMBenchmarkSources(b)
	b.Run("Nested", func(b *testing.B) { benchmarkEnumFSM(b, nested) })
	b.Run("TupleMatch", func(b *testing.B) { benchmarkEnumFSM(b, tupleMatch) })
}
