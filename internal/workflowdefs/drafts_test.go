package workflowdefs

import (
	"testing"
	"time"
)

func TestLabelsSize(t *testing.T) {
	// Each want is octet_length(('<json>'::jsonb)::text) of PostgreSQL 16.
	for _, tc := range []struct {
		name string
		m    map[string]string
		want int
	}{
		{"nil", nil, 2},
		{"empty", map[string]string{}, 2},
		{"one", map[string]string{"k": "v"}, 10},
		{"two", map[string]string{"k": "v", "k2": "v2"}, 22},
		{"escaped", map[string]string{"k": "\"\\\b\f\n\r\t"}, 23},
		{"control", map[string]string{"k": "\x01\x1f"}, 21},
		{"as is", map[string]string{"k": "é/<\x7f"}, 14},
	} {
		if got := LabelsSize(tc.m); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}

// The day is the tenant's, not UTC's.
func TestOffSinceEarlierDay(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	today := at("2026-03-10T00:00:00Z")
	for _, tc := range []struct {
		zone, off string
		want      bool
	}{
		{"UTC", "2026-03-10T00:00:00Z", false},
		{"UTC", "2026-03-09T23:59:59Z", true},
		{"Asia/Kolkata", "2026-03-09T18:30:00Z", false}, // 00:00 on the 10th
		{"Asia/Kolkata", "2026-03-09T18:29:59Z", true},
		{"America/New_York", "2026-03-11T03:59:59Z", false}, // 23:59 on the 10th
		{"America/New_York", "2026-03-10T03:59:59Z", true},  // 23:59 on the 9th
	} {
		off := at(tc.off)
		if got, err := offSinceEarlierDay(&off, today, tc.zone); err != nil || got != tc.want {
			t.Errorf("%s %s = %v, %v, want %v", tc.zone, tc.off, got, err, tc.want)
		}
	}
	if _, err := offSinceEarlierDay(&today, today, "No/Where"); err == nil {
		t.Error("an unknown zone is accepted")
	}
}
