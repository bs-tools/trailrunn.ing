// Package icalendar reads the events of iCalendar (RFC 5545) files, like
// the calendar links of booking systems and Google Calendar, expanding
// repeating events into their occurrences within a window.
package icalendar

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

// Event is an occurrence of a calendar event.
type Event struct {
	Summary  string
	Location string
	// The start and exclusive end. All-day events start and end at
	// midnight in UTC, on their dates.
	Start, End time.Time
	AllDay     bool
}

// maxIterations bounds the occurrences of a repeating event looked at,
// so a rule repeating every minute for years can't take long.
const maxIterations = 20000

// windowsZones are the IANA names of the Windows time zone names Outlook
// and Exchange put in calendars, which Go doesn't know, for the most
// common ones. Times in other unknown zones are taken to be in the user's.
var windowsZones = map[string]string{
	"Pacific Standard Time":          "America/Los_Angeles",
	"Mountain Standard Time":         "America/Denver",
	"US Mountain Standard Time":      "America/Phoenix",
	"Central Standard Time":          "America/Chicago",
	"Eastern Standard Time":          "America/New_York",
	"Atlantic Standard Time":         "America/Halifax",
	"Newfoundland Standard Time":     "America/St_Johns",
	"Alaskan Standard Time":          "America/Anchorage",
	"Hawaiian Standard Time":         "Pacific/Honolulu",
	"GMT Standard Time":              "Europe/London",
	"Greenwich Standard Time":        "Atlantic/Reykjavik",
	"W. Europe Standard Time":        "Europe/Berlin",
	"Romance Standard Time":          "Europe/Paris",
	"Central Europe Standard Time":   "Europe/Budapest",
	"Central European Standard Time": "Europe/Warsaw",
	"E. Europe Standard Time":        "Europe/Chisinau",
	"FLE Standard Time":              "Europe/Helsinki",
	"AUS Eastern Standard Time":      "Australia/Sydney",
	"New Zealand Standard Time":      "Pacific/Auckland",
	"Tokyo Standard Time":            "Asia/Tokyo",
	"India Standard Time":            "Asia/Kolkata",
	"China Standard Time":            "Asia/Shanghai",
	"UTC":                            "UTC",
}

// fixZones replaces the time zones of a component's times that Go doesn't
// know: Windows names with their IANA names, and others by none, so the
// times are taken to be in the user's zone.
func fixZones(comp *ical.Component) {
	for _, name := range []string{ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropExceptionDates, ical.PropRecurrenceDates, ical.PropRecurrenceID} {
		props := comp.Props[name]
		for i := range props {
			tzid := props[i].Params.Get(ical.PropTimezoneID)
			if tzid == "" {
				continue
			}
			if _, err := time.LoadLocation(tzid); err == nil {
				continue
			}
			if iana, ok := windowsZones[tzid]; ok {
				props[i].Params.Set(ical.PropTimezoneID, iana)
			} else {
				props[i].Params.Del(ical.PropTimezoneID)
			}
		}
	}
}

// isDate reports whether a time property is a date, without a time.
func isDate(prop *ical.Prop) bool {
	return prop.ValueType() == ical.ValueDate || (prop.ValueType() == ical.ValueDefault && len(prop.Value) == len("20060102"))
}

// Read reads the events of an iCalendar file occurring within [from, to),
// sorted by start, at most limit of them: the first ones. Times without a
// time zone are in loc, the user's. Cancelled events are left out.
func Read(r io.Reader, loc *time.Location, from, to time.Time, limit int) ([]Event, error) {
	var events []ical.Event
	dec := ical.NewDecoder(r)
	for {
		cal, err := dec.Decode()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if len(events) > 0 {
				// Keep the calendars read before the broken one.
				break
			}
			return nil, fmt.Errorf("not an iCalendar file: %w", err)
		}
		events = append(events, cal.Events()...)
	}

	// Occurrences of repeating events moved or changed on their own are
	// separate events, with the same UID and the start they replace.
	overridden := map[string][]time.Time{}
	for _, e := range events {
		fixZones(e.Component)
		if prop := e.Props.Get(ical.PropRecurrenceID); prop != nil {
			uid, _ := e.Props.Text(ical.PropUID)
			zone := loc
			if isDate(prop) {
				zone = time.UTC
			}
			if t, err := prop.DateTime(zone); err == nil {
				overridden[uid] = append(overridden[uid], t)
			}
		}
	}

	var result []Event
	for _, e := range events {
		if status, _ := e.Status(); status == ical.EventCancelled {
			continue
		}
		startProp := e.Props.Get(ical.PropDateTimeStart)
		if startProp == nil {
			continue
		}
		allDay := isDate(startProp)
		zone := loc
		if allDay {
			zone = time.UTC
		}
		start, err := e.DateTimeStart(zone)
		if err != nil {
			continue
		}
		end, err := e.DateTimeEnd(zone)
		if err != nil || !end.After(start) {
			end = start
			if allDay {
				end = start.AddDate(0, 0, 1)
			}
		}
		summary, _ := e.Props.Text(ical.PropSummary)
		summary = strings.TrimSpace(summary)
		if summary == "" {
			summary = "Busy"
		}
		location, _ := e.Props.Text(ical.PropLocation)
		event := Event{Summary: summary, Location: strings.TrimSpace(location), AllDay: allDay}

		var set interface {
			Iterator() func() (time.Time, bool)
		}
		if e.Props.Get(ical.PropRecurrenceID) == nil && e.Props.Get(ical.PropRecurrenceRule) != nil {
			if s, err := e.RecurrenceSet(zone); err == nil && s != nil {
				set = s
			}
		}
		if set == nil {
			if start.Before(to) && end.After(from) {
				event.Start, event.End = start, end
				result = append(result, event)
			}
			continue
		}
		uid, _ := e.Props.Text(ical.PropUID)
		duration := end.Sub(start)
		days := 0
		if allDay {
			days = int(duration.Hours()/24 + 0.5)
		}
		next := set.Iterator()
		for range maxIterations {
			occurrence, ok := next()
			if !ok || !occurrence.Before(to) {
				break
			}
			occurrenceEnd := occurrence.Add(duration)
			if allDay {
				occurrenceEnd = occurrence.AddDate(0, 0, days)
			}
			if !occurrenceEnd.After(from) {
				continue
			}
			if slices.ContainsFunc(overridden[uid], occurrence.Equal) {
				continue
			}
			event.Start, event.End = occurrence, occurrenceEnd
			result = append(result, event)
		}
	}
	slices.SortStableFunc(result, func(a, b Event) int {
		if c := a.Start.Compare(b.Start); c != 0 {
			return c
		}
		return a.End.Compare(b.End)
	})
	if len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}
