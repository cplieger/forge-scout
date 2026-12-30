package view

import (
	"time"
	_ "time/tzdata" // the image has no zones of its own
)

// lastDays are the first moments of the last n days in zone, today among them, and
// of tomorrow.
func lastDays(now time.Time, zone *time.Location, n int) []time.Time {
	y, m, d := now.In(zone).Date()
	days := make([]time.Time, n+1)
	for i := range days {
		days[i] = dayBegins(y, m, d-n+1+i, zone)
	}
	return days
}

// dayBegins is the first moment of a day in zone. Where the clocks change at
// midnight there is none, or two of them.
func dayBegins(y int, m time.Month, d int, zone *time.Location) time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, zone)
	since, until := t.ZoneBounds()
	if t.Hour() > 12 { // none, and this is the evening before
		return until
	}
	if since.IsZero() {
		return t
	}
	_, now := t.Zone()
	_, before := since.Add(-1).Zone()
	if first := t.Add(time.Duration(now-before) * time.Second); first.Before(since) && first.Day() == t.Day() {
		return first
	}
	return t
}
