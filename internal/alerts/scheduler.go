// Package alerts sends the daily heat alerts.
package alerts

import "time"

// calculate the next time this user should receive a notification
// nextNotify returns the next time the clock in loc shows hour:minute: later
// today, or tomorrow if that has already passed.
func nextNotify(now time.Time, hour, minute int, loc *time.Location) time.Time {
	local := now.In(loc) // the person's date, which can differ from the server's
	next := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
	if !next.After(now) {
		// Not 24 hours later, because days are 23 or 25 hours long when the clocks change.
		next = time.Date(local.Year(), local.Month(), local.Day()+1, hour, minute, 0, 0, loc)
	}
	return next
}
