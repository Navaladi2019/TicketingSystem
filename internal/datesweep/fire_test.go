package datesweep

import (
	"testing"
	"time"
)

func day(s string) time.Time {
	d, err := time.Parse(dateLayout, s)
	if err != nil {
		panic(err)
	}
	return d
}

func TestIsDue(t *testing.T) {
	today := day("2027-03-31")
	for _, tc := range []struct {
		value  string
		offset int
		want   bool
	}{
		{"2027-03-31", 0, true},
		{"2027-04-01", 0, false},
		{"2027-03-30", 0, true},
		// 30 days before the end date.
		{"2027-04-30", -30, true},
		{"2027-05-01", -30, false},
		{"2027-05-31", -30, false},
		// 7 days after.
		{"2027-03-24", 7, true},
		{"2027-03-25", 7, false},
		{"2027-03-23", 7, true},
	} {
		if got := IsDue(day(tc.value), tc.offset, today); got != tc.want {
			t.Errorf("IsDue(%s, %d, %s) = %v, want %v", tc.value, tc.offset, today.Format(dateLayout), got, tc.want)
		}
	}
}

func TestDueValue(t *testing.T) {
	rec := map[string]any{
		"end":      "2027-03-31",
		"null":     nil,
		"text":     "next week",
		"time":     "2027-03-31T10:00:00Z",
		"short":    "2027-3-31",
		"invalid":  "2027-02-30",
		"number":   20270331,
		"padded":   " 2027-03-31",
		"lastyear": "2026-12-31",
	}
	if v, ok := DueValue(rec, "end"); !ok || !v.Equal(day("2027-03-31")) || v.Location() != time.UTC {
		t.Errorf("end = %v, %v", v, ok)
	}
	if v, ok := DueValue(rec, "lastyear"); !ok || !v.Equal(day("2026-12-31")) {
		t.Errorf("lastyear = %v, %v", v, ok)
	}
	for _, f := range []string{"absent", "null", "text", "time", "short", "invalid", "number", "padded"} {
		if v, ok := DueValue(rec, f); ok {
			t.Errorf("DueValue(%s) = %v, true; want false", f, v)
		}
	}
	if _, ok := DueValue(nil, "end"); ok {
		t.Error("DueValue(nil) = true")
	}
}

func TestToday(t *testing.T) {
	for _, zone := range []string{"Nowhere/Atlantis", "", "Local", "utc+5"} {
		if _, err := Today(time.Now(), zone); err == nil {
			t.Errorf("Today(%q) accepted an unknown zone", zone)
		}
	}
	for _, tc := range []struct {
		zone string
		now  time.Time
		want string
	}{
		{"UTC", time.Date(2027, 3, 31, 23, 59, 0, 0, time.UTC), "2027-03-31"},
		// Kolkata is UTC+5:30: local midnight of 1 April is 18:30 UTC on 31 March.
		{"Asia/Kolkata", time.Date(2027, 3, 31, 18, 29, 0, 0, time.UTC), "2027-03-31"},
		{"Asia/Kolkata", time.Date(2027, 3, 31, 18, 31, 0, 0, time.UTC), "2027-04-01"},
		// Los Angeles is on PDT (UTC-7) on 1 April: local midnight is 07:00 UTC.
		{"America/Los_Angeles", time.Date(2027, 4, 1, 6, 59, 0, 0, time.UTC), "2027-03-31"},
		{"America/Los_Angeles", time.Date(2027, 4, 1, 7, 1, 0, 0, time.UTC), "2027-04-01"},
	} {
		got, err := Today(tc.now, tc.zone)
		if err != nil {
			t.Fatalf("Today(%s): %v", tc.zone, err)
		}
		if !got.Equal(day(tc.want)) || got.Location() != time.UTC || got.Hour() != 0 {
			t.Errorf("Today(%s, %s) = %v, want %s at midnight UTC", tc.now, tc.zone, got, tc.want)
		}
	}
}
