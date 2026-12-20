package datesweep

import "github.com/google/uuid"

// Test hooks on the unexported fields (export_test.go builds with this
// package's tests only).

// SetLimit sets how many records one sweep settles before it stops.
func SetLimit(s *Sweeper, n int) { s.limit = n }

// SetPageSize sets the most records one page reads.
func SetPageSize(s *Sweeper, n int) { s.pageSize = n }

// SetFailRecord makes the per-record transaction of record fail with the
// error f returns (nil: no failure).
func SetFailRecord(s *Sweeper, f func(record uuid.UUID) error) { s.failRecord = f }

// SetAfterPage calls f after each page a definition reads, before its
// records are fired.
func SetAfterPage(s *Sweeper, f func(definition uuid.UUID)) { s.afterPage = f }

// PageSQL is the page query for storage ("side" or "slot").
func PageSQL(storage string) string { return pageSQL(storage) }

// PageOrderOnSQL is the planner setting PageSQL and CountSQL run under.
const PageOrderOnSQL = pageOrderOnSQL

// CountSQL is the trial run's count query for storage.
func CountSQL(storage string) string { return countSQL(storage) }

// SetActivitiesLimit sets the limit the activity's Sweeper gets.
func SetActivitiesLimit(a *Activities, n int) { a.limit = n }

// SetFailureCap sets how many failed records stop a definition for the run.
func SetFailureCap(s *Sweeper, n int) { s.failureCap = n }

// ErrClass is errClass: what a log line says about an error.
func ErrClass(err error) string { return errClass(err) }
