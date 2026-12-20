package compiler

import (
	"fmt"
	"strings"
	"time"

	"github.com/nutria-lang/nutriac/token"
)

const maxTimestampBytes = 256
const timestampLayout = "2006-01-02T15:04:05.999999999"

type timestampOrigin uint8

const (
	timestampZ timestampOrigin = iota
	timestampNumeric
	timestampUnknownOffset
)

// Timestamp is an opaque script value. instant is always UTC; the additional
// fields describe the accepted representation and do not affect chronology.
type timestampValue struct {
	instant  time.Time
	zone     string
	minutes  int
	origin   timestampOrigin
	critical bool
}

func datetimeModule() *module {
	return &module{name: "datetime", datetime: true, native: map[string]builtin{
		"Parse":         parseDatetimeBuiltin("Parse", false),
		"TryParse":      parseDatetimeBuiltin("TryParse", true),
		"Format":        formatDatetimeBuiltin("Format", false),
		"FormatUTC":     formatDatetimeBuiltin("FormatUTC", true),
		"Compare":       compareDatetimes,
		"Between":       betweenDatetimes,
		"DurationParts": datetimeDurationParts,
		"Now":           datetimeNow,
	}}
}

func failDatetime(at token.Pos, format string, args ...any) {
	panic(&token.Diagnostic{
		At: at, Range: token.Between(at, at.Point()), Code: token.InvalidDatetime,
		Message: fmt.Sprintf(format, args...),
	})
}

func parseDatetimeBuiltin(name string, recoverInput bool) builtin {
	operation := "datetime." + name
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			failDatetime(at, "%s expects one String argument", operation)
		}
		s, ok := args[0].(string)
		if !ok {
			failDatetime(at, "%s expects String, got %s", operation, typeName(args[0]))
		}
		work := len(s)
		if work > maxTimestampBytes {
			work = maxTimestampBytes
		}
		m.charge(at, 1+work/32)
		value, failure, err := parseTimestamp(s)
		if err != nil {
			failDatetime(at, "%s: embedded time-zone data is unavailable", operation)
		}
		if failure != nil {
			if recoverInput {
				return inputResult{failure: failure}
			}
			failDatetime(at, "%s: %s (%s)", operation, failure.message, failure.code)
		}
		if recoverInput {
			return inputResult{value: value}
		}
		return value
	}
}

func parseTimestamp(s string) (*timestampValue, *inputFailure, error) {
	reject := func(code, message string) (*timestampValue, *inputFailure, error) {
		return nil, &inputFailure{code: code, message: message}, nil
	}
	badSyntax := func() (*timestampValue, *inputFailure, error) {
		return reject("invalid_timestamp", "expected an RFC 3339 timestamp with Z or a numeric offset")
	}
	if len(s) > maxTimestampBytes {
		return reject("timestamp_too_long", "timestamp input exceeds 256 bytes")
	}
	if len(s) < 20 || s[4] != '-' || s[7] != '-' || (s[10] != 'T' && s[10] != 't') ||
		s[13] != ':' || s[16] != ':' {
		return badSyntax()
	}
	year := timestampDigits(s[0:4])
	month := timestampDigits(s[5:7])
	day := timestampDigits(s[8:10])
	hour := timestampDigits(s[11:13])
	minute := timestampDigits(s[14:16])
	second := timestampDigits(s[17:19])
	if year < 0 || month < 1 || month > 12 || day < 1 || day > 31 ||
		hour < 0 || hour > 23 || minute < 0 || minute > 59 || second < 0 || second > 60 {
		return badSyntax()
	}
	i, nanos := 19, 0
	if s[i] == '.' {
		start := i + 1
		i = skipDecimalDigits(s, start)
		if i == start {
			return badSyntax()
		}
		if i-start > 9 {
			return reject("unsupported_precision", "at most nine fractional digits are supported")
		}
		nanos = timestampDigits(s[start:i])
		for n := i - start; n < 9; n++ {
			nanos *= 10
		}
	}
	if i == len(s) {
		return badSyntax()
	}

	origin, offset := timestampZ, 0
	switch s[i] {
	case 'Z', 'z':
		i++
	case '+', '-':
		if len(s)-i < 6 || s[i+3] != ':' {
			return badSyntax()
		}
		h, m := timestampDigits(s[i+1:i+3]), timestampDigits(s[i+4:i+6])
		if h < 0 || h > 23 || m < 0 || m > 59 {
			return badSyntax()
		}
		origin, offset = timestampNumeric, h*60+m
		if s[i] == '-' {
			offset = -offset
			if offset == 0 {
				origin = timestampUnknownOffset // RFC 9557: same semantics as Z.
			}
		}
		i += 6
	default:
		return badSyntax()
	}

	zone, critical := "", false
	if i < len(s) {
		if s[i] != '[' {
			return badSyntax()
		}
		for i < len(s) {
			if s[i] != '[' {
				return badSyntax()
			}
			end := strings.IndexByte(s[i+1:], ']')
			if end < 0 {
				return badSyntax()
			}
			start := i + 1
			end += start
			required := start < end && s[start] == '!'
			if required {
				start++
			}
			tag := s[start:end]
			if tag == "" || strings.ContainsAny(tag, "[!") {
				return badSyntax()
			}
			if zone != "" || strings.ContainsRune(tag, '=') || tag[0] == '+' || tag[0] == '-' {
				return reject("unsupported_annotation", "only one named time-zone suffix is supported")
			}
			if !validTimestampZone(tag) {
				return badSyntax()
			}
			zone, critical = strings.Clone(tag), required
			i = end + 1
		}
	}

	// Use UTC for construction, then apply the parsed offset ourselves.
	// time.Parse and time.LoadLocation can otherwise inspect the host.
	if second == 60 {
		return reject("unsupported_leap_second", "leap-second notation is not supported")
	}
	wall := time.Date(year, time.Month(month), day, hour, minute, second, nanos, time.UTC)
	if wall.Day() != day {
		return badSyntax()
	}
	instant := wall.Add(-time.Duration(offset) * time.Minute)
	if instant.Year() < 0 || instant.Year() > 9999 {
		return reject("timestamp_out_of_range", "the UTC instant is outside years 0000 through 9999")
	}
	if zone != "" {
		location, known, err := lookupDatetimeZone(zone)
		if err != nil {
			return nil, nil, err
		}
		if !known {
			return reject("unknown_time_zone", "time zone is not present in the pinned database")
		}
		if origin == timestampNumeric {
			_, actual := instant.In(location).Zone()
			if offset*60 != actual {
				return reject("offset_zone_mismatch", "numeric offset disagrees with the named zone at this instant")
			}
		}
	}
	return &timestampValue{instant: instant, zone: zone, minutes: offset, origin: origin, critical: critical}, nil, nil
}

func timestampDigits(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < '0' || b > '9' {
			return -1
		}
		n = n*10 + int(b-'0')
	}
	return n
}

func validTimestampZone(zone string) bool {
	for _, part := range strings.Split(zone, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
		for i := 0; i < len(part); i++ {
			b := part[i]
			letter := b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
			if !letter && b != '.' && b != '_' &&
				!(i > 0 && (b >= '0' && b <= '9' || b == '-' || b == '+')) {
				return false
			}
		}
	}
	return true
}

func (v *timestampValue) format(utc bool) string {
	var dst [maxTimestampBytes]byte
	if utc {
		return string(v.instant.AppendFormat(dst[:0], timestampLayout+"Z"))
	}
	b := v.instant.Add(time.Duration(v.minutes)*time.Minute).AppendFormat(dst[:0], timestampLayout)
	switch v.origin {
	case timestampZ:
		b = append(b, 'Z')
	case timestampUnknownOffset:
		b = append(b, "-00:00"...)
	case timestampNumeric:
		n := v.minutes
		sign := byte('+')
		if n < 0 {
			sign, n = '-', -n
		}
		h, m := byte(n/60), byte(n%60)
		b = append(b, sign, '0'+h/10, '0'+h%10, ':', '0'+m/10, '0'+m%10)
	}
	if v.zone != "" {
		b = append(b, '[')
		if v.critical {
			b = append(b, '!')
		}
		b = append(b, v.zone...)
		b = append(b, ']')
	}
	return string(b)
}

func formatDatetimeBuiltin(name string, utc bool) builtin {
	operation := "datetime." + name
	return func(_ *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			failDatetime(at, "%s expects one Timestamp argument", operation)
		}
		v, ok := args[0].(*timestampValue)
		if !ok {
			failDatetime(at, "%s expects Timestamp, got %s", operation, typeName(args[0]))
		}
		return v.format(utc)
	}
}

func compareDatetimes(_ *machine, at token.Pos, args []any) any {
	if len(args) != 2 {
		failDatetime(at, "datetime.Compare expects two Timestamp arguments")
	}
	a, aok := args[0].(*timestampValue)
	b, bok := args[1].(*timestampValue)
	if !aok || !bok {
		failDatetime(at, "datetime.Compare expects two Timestamps, got %s and %s", typeName(args[0]), typeName(args[1]))
	}
	return int64(a.instant.Compare(b.instant))
}
