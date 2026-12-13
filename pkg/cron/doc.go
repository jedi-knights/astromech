// Package cron is a Linux-cron-compatible scheduler for Go.
//
// The format accepted by [Parse] matches cron(5): five whitespace-
// separated fields (minute, hour, day-of-month, month, day-of-week)
// plus the Vixie keyword aliases (@hourly, @daily, @weekly, @monthly,
// @yearly/@annually, @midnight). Named months (JAN, FEB, …) and days
// (SUN, MON, …) are accepted case-insensitively. The non-obvious
// Vixie semantic — when BOTH day-of-month and day-of-week are
// restricted, the entry fires when either matches — is implemented
// per [SpecSchedule.Next].
//
// The scheduler uses a single central timer driven by the earliest
// entry's next fire time. Adds, removes, and snapshot reads all go
// through a control channel, so entries are a simple slice guarded
// by the main loop rather than a lock.
//
// Keep [Schedule] narrow — Next(time.Time) time.Time is the whole
// seam. A non-cron schedule (fire once at a fixed instant, fire at
// dawn in a location, …) only needs to implement that one method to
// plug into the scheduler.
package cron
