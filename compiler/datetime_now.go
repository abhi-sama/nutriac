package compiler

import "github.com/nutria-lang/nutriac/token"

func datetimeNow(m *machine, at token.Pos, args []any) any {
	if len(args) != 0 {
		failDatetime(at, "datetime.Now expects no arguments")
	}
	if m.testing || m.testFixture || m.clock == nil {
		panic(&token.Diagnostic{
			At: at, Range: token.Between(at, at.Point()), Code: token.ClockDenied,
			Message:      "datetime.Now: wall-clock access is unavailable for this run",
			MissingGrant: !m.testing && !m.testFixture && m.embedded == nil,
		})
	}
	m.step(at)
	// UTC also removes the host's monotonic reading. A script receives a
	// normal timestamp, with no hidden platform or time-zone state.
	instant := m.clock().UTC()
	if instant.Year() < 0 || instant.Year() > 9999 {
		failDatetime(at, "datetime.Now: the clock returned an instant outside years 0000 through 9999")
	}
	return &timestampValue{instant: instant, origin: timestampZ}
}
