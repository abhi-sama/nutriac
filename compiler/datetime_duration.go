package compiler

import (
	"time"

	"github.com/nutria-lang/nutriac/token"
)

// durationValue is immutable. The nanosecond remainder is strictly between
// -1e9 and 1e9. If both parts are nonzero, their signs agree.
type durationValue struct {
	seconds   int64
	remainder int64
}

func betweenDatetimes(_ *machine, at token.Pos, args []any) any {
	if len(args) != 2 {
		failDatetime(at, "datetime.Between expects two Timestamp arguments")
	}
	start, startOK := args[0].(*timestampValue)
	end, endOK := args[1].(*timestampValue)
	if !startOK || !endOK {
		failDatetime(at, "datetime.Between expects two Timestamps, got %s and %s", typeName(args[0]), typeName(args[1]))
	}
	return elapsedDuration(start.instant, end.instant)
}

func elapsedDuration(start, end time.Time) durationValue {
	// Parsed UTC instants are confined to years 0000–9999, so their whole
	// Unix-second difference fits in Int. Time.Sub would saturate after
	// about 292 years, and UnixNano cannot represent this full date range.
	const nanosPerSecond = int64(time.Second)
	s := end.Unix() - start.Unix()
	ns := int64(end.Nanosecond() - start.Nanosecond())
	switch {
	case s > 0 && ns < 0:
		s--
		ns += nanosPerSecond
	case s < 0 && ns > 0:
		s++
		ns -= nanosPerSecond
	}
	return durationValue{seconds: s, remainder: ns}
}

func datetimeDurationParts(_ *machine, at token.Pos, args []any) any {
	if len(args) != 1 {
		failDatetime(at, "datetime.DurationParts expects one Duration argument")
	}
	d, ok := args[0].(durationValue)
	if !ok {
		failDatetime(at, "datetime.DurationParts expects Duration, got %s", typeName(args[0]))
	}
	pair := newTupleValue(2)
	pair.items[0], pair.items[1] = d.seconds, d.remainder
	return pair
}
