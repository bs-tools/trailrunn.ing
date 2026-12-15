package icalendar

import (
	"strings"
	"testing"
	"time"
)

const calendar = `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//Clinic//Booking//EN
BEGIN:VEVENT
UID:physio-1
DTSTART;TZID=America/Vancouver:20261216T173000
DTEND;TZID=America/Vancouver:20261216T181500
SUMMARY:Physiotherapy
LOCATION:Main St Clinic
END:VEVENT
BEGIN:VEVENT
UID:rmt
DTSTART;TZID=Pacific Standard Time:20261207T090000
DURATION:PT1H
RRULE:FREQ=WEEKLY;COUNT=6
EXDATE;TZID=Pacific Standard Time:20261221T090000
SUMMARY:Massage
END:VEVENT
BEGIN:VEVENT
UID:rmt
RECURRENCE-ID;TZID=Pacific Standard Time:20261214T090000
DTSTART;TZID=Pacific Standard Time:20261215T100000
DTEND;TZID=Pacific Standard Time:20261215T110000
SUMMARY:Massage (moved)
END:VEVENT
BEGIN:VEVENT
UID:holiday
DTSTART;VALUE=DATE:20261225
DTEND;VALUE=DATE:20261227
SUMMARY:Family visit
END:VEVENT
BEGIN:VEVENT
UID:cancelled
DTSTART:20261217T180000Z
DTEND:20261217T190000Z
SUMMARY:Cancelled thing
STATUS:CANCELLED
END:VEVENT
BEGIN:VEVENT
UID:floating
DTSTART:20261218T120000
SUMMARY:
END:VEVENT
BEGIN:VEVENT
UID:old
DTSTART:20261101T120000Z
DTEND:20261101T130000Z
SUMMARY:Too early
END:VEVENT
END:VCALENDAR
`

func TestRead(t *testing.T) {
	t.Parallel()
	la, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	// Vancouver stays on UTC-7 all year from 2026, an hour ahead of Los
	// Angeles in winter, the user's zone here.
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, la)
	to := from.AddDate(0, 0, 30)
	events, err := Read(strings.NewReader(strings.ReplaceAll(calendar, "\n", "\r\n")), la, from, to, 100)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range events {
		start, end := e.Start.In(la).Format("Jan 2 15:04"), e.End.In(la).Format("Jan 2 15:04")
		if e.AllDay {
			start, end = e.Start.UTC().Format("Jan 2"), e.End.UTC().Format("Jan 2")
		}
		got = append(got, e.Summary+"|"+e.Location+"|"+start+"|"+end)
	}
	want := []string{
		// Dec 7 is before the window, Dec 14 moved to the 15th, and Dec 21
		// is an exception.
		"Massage (moved)||Dec 15 10:00|Dec 15 11:00",
		"Physiotherapy|Main St Clinic|Dec 16 16:30|Dec 16 17:15",
		"Busy||Dec 18 12:00|Dec 18 12:00",
		"Family visit||Dec 25|Dec 27",
		"Massage||Dec 28 09:00|Dec 28 10:00",
		"Massage||Jan 4 09:00|Jan 4 10:00",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got events\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	limited, err := Read(strings.NewReader(calendar), la, from, to, 2)
	if err != nil || len(limited) != 2 || limited[1].Summary != "Physiotherapy" {
		t.Errorf("got %v, %v with a limit of 2, want the first two events", limited, err)
	}
	if _, err := Read(strings.NewReader("<html>Sign in</html>"), la, from, to, 10); err == nil {
		t.Error("read a web page as a calendar")
	}
}
