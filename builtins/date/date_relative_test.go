package date

import (
	"testing"
	"time"
)

// relNow is the fixed "now" the relative-date tests inject.
var relNow = time.Date(2026, 1, 10, 8, 30, 15, 0, time.UTC)

// Every want below was produced by GNU coreutils date 8.32:
//
//	TZ=UTC date -u -d "$in" +%Y-%m-%dT%H:%M:%S.%NZ
//
// For rows without an absolute date, $in was prefixed with
// "2026-01-10T08:30:15Z" (relNow), which GNU treats the same way as
// relative items applied to the current time. Rows that start with a
// signed item followed by ago/hence used "2026-01-10T08:30:15+00:00"
// instead: after a zone name GNU rejects that shape.
var relativeDateCases = []struct {
	in, want string
}{
	{"2026-01-10 -72 hours", "2026-01-07T00:00:00.000000000Z"},
	{"2026-01-10 +72 hours", "2026-01-13T00:00:00.000000000Z"},
	{"2026-01-10 72 hours ago", "2026-01-07T00:00:00.000000000Z"},
	{"2026-01-10T00:00:00Z -72 hours", "2026-01-07T00:00:00.000000000Z"},
	{"2026-01-10T00:00:00Z +3 days", "2026-01-13T00:00:00.000000000Z"},
	{"2026-01-10T00:00:00Z yesterday", "2026-01-09T00:00:00.000000000Z"},
	{"2026-01-10T00:00:00+05:00 -3 days", "2026-01-06T19:00:00.000000000Z"},
	{"2026-01-10T00:00:00.5Z +1 hour", "2026-01-10T01:00:00.500000000Z"},
	{"2026-01-10T00:00:00.123456789Z 1 hour ago", "2026-01-09T23:00:00.123456789Z"},
	{"2026-01-10 12:00:00 1 day ago", "2026-01-09T12:00:00.000000000Z"},
	{"2026-01-10 12:00:00 3 days", "2026-01-13T12:00:00.000000000Z"},
	{"2026-01-10 12:00:00 72 hours ago", "2026-01-07T12:00:00.000000000Z"},
	{"2026-01-10 12:00:00 1 day -2 hours", "2026-01-11T10:00:00.000000000Z"},
	{"2026-01-10 12:00:00 next week", "2026-01-17T12:00:00.000000000Z"},
	{"2026-01-10 12:00:00 hour ago", "2026-01-10T11:00:00.000000000Z"},
	{"2026-01-10 12:00:00 - day", "2026-01-11T12:00:00.000000000Z"},
	{"2026-01-10T12:00:00 1 day ago", "2026-01-09T12:00:00.000000000Z"},
	{"2026-01-10 1 day 2 hours ago", "2026-01-10T22:00:00.000000000Z"},
	{"2026-01-10 1 day -2 hours ago", "2026-01-11T02:00:00.000000000Z"},
	{"2026-01-10 -1 day 2 hours ago", "2026-01-08T22:00:00.000000000Z"},
	{"2026-01-10 2 hours ago 1 day", "2026-01-10T22:00:00.000000000Z"},
	{"2026-01-10 3 days ago -2 hours", "2026-01-06T22:00:00.000000000Z"},
	{"2026-01-10 +1 week -2 days", "2026-01-15T00:00:00.000000000Z"},
	{"2026-01-10 1 fortnight", "2026-01-24T00:00:00.000000000Z"},
	{"2026-01-10 2 fortnights ago", "2025-12-13T00:00:00.000000000Z"},
	{"2026-01-10 3 SECS", "2026-01-10T00:00:03.000000000Z"},
	{"2026-01-10 5 mins ago", "2026-01-09T23:55:00.000000000Z"},
	{"2026-01-10 1 sec ago", "2026-01-09T23:59:59.000000000Z"},
	{"2026-01-10 1 seconds", "2026-01-10T00:00:01.000000000Z"},
	{"2026-01-10 2 Years", "2028-01-10T00:00:00.000000000Z"},
	{"2026-01-10 1 Hour AGO", "2026-01-09T23:00:00.000000000Z"},
	{"2026-01-10 next day", "2026-01-11T00:00:00.000000000Z"},
	{"2026-01-10 last month", "2025-12-10T00:00:00.000000000Z"},
	{"2026-01-10 this week", "2026-01-10T00:00:00.000000000Z"},
	{"2026-01-10 NEXT WEEK", "2026-01-17T00:00:00.000000000Z"},
	{"2026-01-10 next week ago", "2026-01-03T00:00:00.000000000Z"},
	{"2026-01-10 last week ago", "2026-01-17T00:00:00.000000000Z"},
	{"2026-01-10 day", "2026-01-11T00:00:00.000000000Z"},
	{"2026-01-10 days", "2026-01-11T00:00:00.000000000Z"},
	{"2026-01-10 3 day hours", "2026-01-13T01:00:00.000000000Z"},
	{"2026-01-10 72hours ago", "2026-01-07T00:00:00.000000000Z"},
	{"2026-01-10 +72hours", "2026-01-13T00:00:00.000000000Z"},
	{"2026-01-10 1 day1 hour", "2026-01-11T01:00:00.000000000Z"},
	{"2026-01-10 --1 day", "2026-01-09T00:00:00.000000000Z"},
	{"2026-01-10 + 1 day", "2026-01-11T00:00:00.000000000Z"},
	{"2026-01-10 - 1 day", "2026-01-09T00:00:00.000000000Z"},
	{"2026-01-10 1 day ago -", "2026-01-09T00:00:00.000000000Z"},
	{"2026-01-10 +", "2026-01-10T00:00:00.000000000Z"},
	{"2026-01-10 00003 days", "2026-01-13T00:00:00.000000000Z"},
	{"2026-01-10 -0 days", "2026-01-10T00:00:00.000000000Z"},
	{"2026-01-10 0 days ago", "2026-01-10T00:00:00.000000000Z"},
	{"2026-01-10 1 day hence", "2026-01-11T00:00:00.000000000Z"},
	{"2026-01-10 next week hence", "2026-01-17T00:00:00.000000000Z"},
	{"2026-01-10   -3   days  ", "2026-01-07T00:00:00.000000000Z"},
	{"2026-01-10 tomorrow tomorrow", "2026-01-12T00:00:00.000000000Z"},
	{"2026-01-10 yesterday 1 day ago", "2026-01-08T00:00:00.000000000Z"},
	{"2026-01-10 now", "2026-01-10T00:00:00.000000000Z"},
	{"2026-01-10 today", "2026-01-10T00:00:00.000000000Z"},
	{"2026-01-10 2027 days", "2031-07-30T00:00:00.000000000Z"},
	{"2026-01-10 1 month 2 years ago 3 weeks", "2024-03-02T00:00:00.000000000Z"},
	{"2026-01-10 300000 years", "302026-01-10T00:00:00.000000000Z"},
	{"2026-01-10 100000000 hours", "13433-12-21T16:00:00.000000000Z"},
	{"2026-03-31 -1 month", "2026-03-03T00:00:00.000000000Z"},
	{"2026-03-31 1 month ago", "2026-03-03T00:00:00.000000000Z"},
	{"2026-01-31 +1 month", "2026-03-03T00:00:00.000000000Z"},
	{"2024-02-29 +1 year", "2025-03-01T00:00:00.000000000Z"},
	{"2024-02-29 -1 year", "2023-03-01T00:00:00.000000000Z"},
	{"2026-03-31 -1 month -1 day", "2026-03-02T00:00:00.000000000Z"},
	{"2026-01-31 1 month 1 day", "2026-03-04T00:00:00.000000000Z"},
	{"2026-01-31 +1 day +1 month", "2026-03-04T00:00:00.000000000Z"},
	{"2026-01-30 +1 month -1 day", "2026-03-01T00:00:00.000000000Z"},
	{"2026-03-31 13 months ago", "2025-03-03T00:00:00.000000000Z"},
	{"Sat Jan 10 00:00:00 UTC 2026 -3 days", "2026-01-07T00:00:00.000000000Z"},
	{"Jan 10 00:00:00 2026 3 days ago", "2026-01-07T00:00:00.000000000Z"},
	{"Jan 10 2026 -3 days", "2026-01-07T00:00:00.000000000Z"},
	{"Jan 10 2026 2027 days", "2031-07-30T00:00:00.000000000Z"},
	{"Sat, 10 Jan 2026 00:00:00 +0000 -3 days", "2026-01-07T00:00:00.000000000Z"},
	{"Sat, 10 Jan 2026 00:00:00 UTC -3 days", "2026-01-07T00:00:00.000000000Z"},
	{"10 Jan 26 00:00 +0000 -3 days", "2026-01-07T00:00:00.000000000Z"},
	{"10 Jan 26 00:00 UTC -3 days", "2026-01-07T00:00:00.000000000Z"},
	{"2026-01-10T00:00:00+05:00 -3 days ago", "2026-01-12T19:00:00.000000000Z"},
	{"2026-01-10 -3 days ago", "2026-01-13T00:00:00.000000000Z"},
	{"Sat, 10 Jan 2026 00:00:00 +0000 -3 days ago", "2026-01-13T00:00:00.000000000Z"},
	{"10 Jan 26 00:00 +0000 +3 days hence", "2026-01-13T00:00:00.000000000Z"},
	{"2026-01-10T00:00:00Z -3 days 1 hour ago", "2026-01-06T23:00:00.000000000Z"},
	{"2026-01-10T00:00:00Z 1 hour -3 days ago", "2026-01-13T01:00:00.000000000Z"},
	{"Jan 10 2026 -3 days -1 hour ago", "2026-01-07T01:00:00.000000000Z"},
	{"Jan 10 2026 3 days ago -2 hours", "2026-01-06T22:00:00.000000000Z"},
	{"2026-01-10T00:00:00Z next week ago", "2026-01-03T00:00:00.000000000Z"},
	{"2026-01-10T00:00:00Z -3 days", "2026-01-07T00:00:00.000000000Z"},
	{"Sat, 10 Jan 2026 00:00:00 UTC 3 days ago", "2026-01-07T00:00:00.000000000Z"},
	{"2026-01-10 12:00:00 now -3 days", "2026-01-07T12:00:00.000000000Z"},
	{"2026-01-10 12:00:00 next week -3 days", "2026-01-14T12:00:00.000000000Z"},
	// No absolute date: relative to relNow.
	{"72 hours ago", "2026-01-07T08:30:15.000000000Z"},
	{"-72 hours", "2026-01-07T08:30:15.000000000Z"},
	{"+3 days", "2026-01-13T08:30:15.000000000Z"},
	{"hour ago", "2026-01-10T07:30:15.000000000Z"},
	{"next day", "2026-01-11T08:30:15.000000000Z"},
	{"last month", "2025-12-10T08:30:15.000000000Z"},
	{"next week", "2026-01-17T08:30:15.000000000Z"},
	{"this week", "2026-01-10T08:30:15.000000000Z"},
	{"yesterday", "2026-01-09T08:30:15.000000000Z"},
	{"tomorrow", "2026-01-11T08:30:15.000000000Z"},
	{"today -3 days", "2026-01-07T08:30:15.000000000Z"},
	{"yesterday -72 hours", "2026-01-06T08:30:15.000000000Z"},
	{"next week -1 day", "2026-01-16T08:30:15.000000000Z"},
	{"1 day 2 hours ago", "2026-01-11T06:30:15.000000000Z"},
	{"2 weeks ago", "2025-12-27T08:30:15.000000000Z"},
	{"-3 days ago", "2026-01-13T08:30:15.000000000Z"},
	{"+3 days hence", "2026-01-13T08:30:15.000000000Z"},
}

func TestParseDateStringRelative(t *testing.T) {
	for _, tc := range relativeDateCases {
		got, err := parseDateString(tc.in, relNow, time.UTC)
		if err != nil {
			t.Errorf("%q: unexpected error %v", tc.in, err)
			continue
		}
		if s := got.UTC().Format("2006-01-02T15:04:05.000000000Z"); s != tc.want {
			t.Errorf("%q: got %s want %s", tc.in, s, tc.want)
		}
	}
}

// GNU date 8.32 rejects all of these too.
var gnuInvalidDates = []string{
	"2026-01-10 ago",
	"2026-01-10 1 hour ago ago",
	"2026-01-10 1 day ago ago",
	"2026-01-10 1 ago",
	"2026-01-10 1.5 hours",
	"2026-01-10 next 2 days",
	"2026-01-10 last 2 days",
	"2026-01-10 next next week",
	"2026-01-10 next",
	"2026-01-10 last",
	"2026-01-10 1 day,",
	"2026-01-10 1 day and 2 hours",
	"2026-01-10 3 dayz",
	"2026-01-10 1 hr",
	"2026-01-10 hence",
	"2026-01-10 1 day hence ago",
	"2026-01-10 yesterday hence",
	"yesterday ago",
	"today ago",
	"now ago",
	"AGO",
	"this 2 days",
	"@1700000000 -1 day",
	"@1700000000 1 day ago",
	"2026-01-10 12:00:00 -72 hours",
	"2026-01-10T12:00:00 -72 hours",
	"2026-01-10 12:00:00 - 72 hours",
	"2026-01-10 12:00:00 -72hours",
	"2026-01-10 3000000000 years",
	"2026-01-10 3000000000 months",
	"2026-01-10 2147483647 days",
	"2026-01-10 99999999999999999999 days",
	"2026-01-10 9223372036854775807 seconds",
	"monday ago",
	"mondays",
	"satur",
	"monday monday",
	// A signed item followed by ago/hence right after a zone name or
	// a year: GNU binds the signed item to the zone or year.
	"2026-01-10T00:00:00Z -72 hours ago",
	"2026-01-10T00:00:00Z +3 days hence",
	"2026-01-10T00:00:00.5Z -1 hour ago",
	"2026-01-10T00:00:00Z -3 days hence 1 hour",
	"2026-01-10T00:00:00z -3 days ago",
	"Sat, 10 Jan 2026 00:00:00 UTC -3 days ago",
	"10 Jan 26 00:00 UTC -3 days ago",
	"Sat Jan 10 00:00:00 UTC 2026 -3 days ago",
	"Jan 10 00:00:00 2026 -3 days ago",
	"Jan 10 2026 +3 days hence",
	"Jan 10 2026 -3 days ago 1 hour",
}

// GNU date 8.32 accepts these, but they are deliberately left
// unsupported (see DECISIONS.md, "date -d relative items").
var unsupportedDates = []string{
	// GNU reads a signed number right after a time of day as a zone
	// offset: "12:00:00 -3 days" is zone -03 plus one day.
	"2026-01-10 12:00:00 -3 days",
	"2026-01-10 12:00:00 +1 day",
	"2026-01-10 12:00:00 + 3 days",
	"2026-01-10T12:00:00 -3 days",
	"2026-01-10 12:00:00 -0500",
	"2026-01-10 12:00:00 -05:00 1 day ago",
	// A bare number is a time of day or a year in GNU.
	"2026-01-10 1",
	"2026-01-10 1 day 1",
	// Relative items before the date, or glued to it.
	"-3 days 2026-01-10",
	"2026-01-10T00:00:00Z1 day",
	// Day-of-week items.
	"monday",
	"next monday",
	"last friday",
	"2026-01-10 monday",
	"mon.",
	"monday,",
	// Ordinal words other than next/last/this, and military zones.
	"2026-01-10 third day",
	"2026-01-10 first week",
	"2026-01-10 a",
	// Empty or sign-only input (GNU: midnight today). These were
	// errors before relative items were added and stay errors.
	"",
	"   ",
	"-",
	"+",
}

func TestParseDateStringInvalid(t *testing.T) {
	for _, list := range [][]string{gnuInvalidDates, unsupportedDates} {
		for _, in := range list {
			if got, err := parseDateString(in, relNow, time.UTC); err == nil {
				t.Errorf("%q: got %s, want an error", in, got.UTC().Format(time.RFC3339Nano))
			}
		}
	}
}

// A date written with a zone keeps GNU's rule of doing calendar math
// in that zone's fixed offset; with no absolute date the math runs in
// $TZ wall-clock time. Wants from GNU date 8.32 with
// TZ='EST5EDT,M3.2.0,M11.1.0' (America/New_York for 2026).
func TestParseDateStringZones(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("no tzdata: %v", err)
	}
	cases := []struct {
		in   string
		now  time.Time
		want string
	}{
		{"2026-03-07T12:00:00-05:00 1 day", time.Time{}, "2026-03-08T13:00:00-0400"},
		{"2026-03-07T12:00:00-05:00 24 hours", time.Time{}, "2026-03-08T13:00:00-0400"},
		{"2026-03-07T12:00:00-05:00 tomorrow", time.Time{}, "2026-03-08T13:00:00-0400"},
		{"2026-03-09T12:00:00-04:00 1 month ago", time.Time{}, "2026-02-09T11:00:00-0500"},
		{"2026-03-09T12:00:00Z 1 week ago", time.Time{}, "2026-03-02T07:00:00-0500"},
		{"Sat, 07 Mar 2026 12:00:00 -0500 1 day", time.Time{}, "2026-03-08T13:00:00-0400"},
		// No absolute date: wall-clock days in $TZ, elapsed hours.
		// GNU gives the same for "2026-03-07 12:00:00 1 day" etc.
		{"1 day", time.Date(2026, 3, 7, 12, 0, 0, 0, ny), "2026-03-08T12:00:00-0400"},
		{"24 hours", time.Date(2026, 3, 7, 12, 0, 0, 0, ny), "2026-03-08T13:00:00-0400"},
		{"1 week ago", time.Date(2026, 3, 9, 12, 0, 0, 0, ny), "2026-03-02T12:00:00-0500"},
	}
	for _, tc := range cases {
		got, err := parseDateString(tc.in, tc.now, ny)
		if err != nil {
			t.Errorf("%q: unexpected error %v", tc.in, err)
			continue
		}
		if s := got.In(ny).Format("2006-01-02T15:04:05-0700"); s != tc.want {
			t.Errorf("%q: got %s want %s", tc.in, s, tc.want)
		}
	}
}

func TestParseDateStringNowForms(t *testing.T) {
	for _, in := range []string{"now", "today", "NOW", " today "} {
		got, err := parseDateString(in, relNow, time.UTC)
		if err != nil || !got.Equal(relNow) {
			t.Errorf("%q: got %v, %v", in, got, err)
		}
	}
}
