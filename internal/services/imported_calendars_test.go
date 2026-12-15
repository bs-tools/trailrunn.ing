package services_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	calendarsv1 "github.com/bs-tools/trailrunn.ing/internal/gen/calendars/v1"
	"github.com/bs-tools/trailrunn.ing/internal/gen/calendars/v1/calendarsv1connect"
	usersv1 "github.com/bs-tools/trailrunn.ing/internal/gen/users/v1"
)

// fakeCalendarFiles serves calendar files by path over TLS, as calendar
// links are https.
type fakeCalendarFiles struct {
	srv   *httptest.Server
	mu    sync.Mutex
	files map[string]string
}

func newFakeCalendarFiles(t *testing.T) *fakeCalendarFiles {
	f := &fakeCalendarFiles{files: map[string]string{}}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		body, ok := f.files[r.URL.Path]
		f.mu.Unlock()
		switch {
		case !ok:
			http.NotFound(w, r)
		case body == "500":
			http.Error(w, "down", http.StatusInternalServerError)
		default:
			w.Header().Set("Content-Type", "text/calendar")
			_, _ = w.Write([]byte(body))
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeCalendarFiles) set(path, body string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[path] = body
	return f.srv.URL + path
}

// icsCalendar wraps events in a calendar.
func icsCalendar(events ...string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\n" + strings.Join(events, "") + "END:VCALENDAR\r\n"
}

// icsEvent is a timed event in Vancouver.
func icsEvent(uid, summary string, start time.Time, minutes int) string {
	const layout = "20060102T150405"
	return fmt.Sprintf("BEGIN:VEVENT\r\nUID:%s\r\nDTSTART;TZID=America/Vancouver:%s\r\nDTEND;TZID=America/Vancouver:%s\r\nSUMMARY:%s\r\nLOCATION:Main St Clinic\r\nEND:VEVENT\r\n",
		uid, start.Format(layout), start.Add(time.Duration(minutes)*time.Minute).Format(layout), summary)
}

func TestImportedCalendars(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.users.SetTimeZone(ctx, usersv1.SetTimeZoneRequest_builder{TimeZone: "America/Vancouver"}.Build()); err != nil {
		t.Fatal(err)
	}
	vancouver, err := time.LoadLocation("America/Vancouver")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(vancouver)
	day := func(offset, hour, minute int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+offset, hour, minute, 0, 0, vancouver)
	}
	date := func(offset int) string { return day(offset, 0, 0).Format(time.DateOnly) }
	allDay := fmt.Sprintf("BEGIN:VEVENT\r\nUID:trip\r\nDTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\nSUMMARY:Trip\r\nEND:VEVENT\r\n",
		day(5, 0, 0).Format("20060102"), day(7, 0, 0).Format("20060102"))
	physio := e.calendarFiles.set("/physio.ics", icsCalendar(
		icsEvent("p1", "Physiotherapy", day(2, 16, 30), 45),
		allDay,
		icsEvent("p2", "Physiotherapy", day(40, 9, 0), 45),
	))
	create := func(client calendarsv1connect.CalendarServiceClient, name, link string) (*calendarsv1.ImportedCalendar, error) {
		resp, err := client.CreateImportedCalendar(ctx, calendarsv1.CreateImportedCalendarRequest_builder{Name: name, Url: link}.Build())
		return resp.GetCalendar(), err
	}

	// Calendar links are credentials, so API tokens can't add them.
	if _, err := create(e.calendarsAPI, "Physio", physio); err == nil {
		t.Error("added a calendar with an API token, want only the session to")
	}
	for name, link := range map[string]string{
		"not https":   strings.Replace(physio, "https://", "http://", 1),
		"no calendar": e.calendarFiles.srv.URL + "/missing.ics",
		"a web page":  e.calendarFiles.set("/page", "<html><body>Sign in</body></html>"),
	} {
		_, err := create(e.calendarsSession, "Physio", link)
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("got %v adding %s, want INVALID_ARGUMENT", err, name)
		}
		if strings.Contains(fmt.Sprint(err), e.calendarFiles.srv.URL) {
			t.Errorf("got error %v naming the link, a secret", err)
		}
	}
	if _, err := create(e.calendarsSession, " ", physio); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("got %v adding a calendar without a name, want INVALID_ARGUMENT", err)
	}

	cal, err := create(e.calendarsSession, "Physio", physio)
	if err != nil {
		t.Fatalf("CreateImportedCalendar: %v", err)
	}
	if cal.GetName() != "Physio" || cal.GetHost() != "127.0.0.1" || cal.GetEventCount() != 3 || cal.GetFetchTime() == nil || cal.GetFetchError() != "" {
		t.Errorf("got calendar %v, want Physio on 127.0.0.1 with its 3 events", cal)
	}

	list := func(start, end string) []string {
		t.Helper()
		resp, err := e.calendarsAPI.ListCalendarEvents(ctx, calendarsv1.ListCalendarEventsRequest_builder{StartDate: start, EndDate: end}.Build())
		if err != nil {
			t.Fatalf("ListCalendarEvents: %v", err)
		}
		var got []string
		for _, ev := range resp.GetEvents() {
			got = append(got, fmt.Sprintf("%s %s %s-%s %s %s", ev.GetDate(), ev.GetEndDate(), ev.GetStartLocalTime(), ev.GetEndLocalTime(), ev.GetSummary(), ev.GetCalendarName()))
		}
		return got
	}
	// The next two weeks by default, in the user's time zone.
	want := []string{
		date(2) + " " + date(2) + " 16:30-17:15 Physiotherapy Physio",
		date(5) + " " + date(6) + " - Trip Physio",
	}
	if got := list("", ""); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got events\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// A trip that started before the dates but goes on into them is
	// listed.
	if got := list(date(6), date(45)); len(got) != 2 || !strings.Contains(got[0], "Trip") || !strings.Contains(got[1], date(40)+" "+date(40)+" 09:00-09:45") {
		t.Errorf("got events %v from the trip's second day, want the trip and the later physio", got)
	}
	if _, err := e.calendarsAPI.ListCalendarEvents(ctx, calendarsv1.ListCalendarEventsRequest_builder{StartDate: date(0), EndDate: date(200)}.Build()); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("got %v listing 200 days, want INVALID_ARGUMENT", err)
	}

	// A booked appointment shows up once fetched again.
	e.calendarFiles.set("/physio.ics", icsCalendar(
		icsEvent("p1", "Physiotherapy", day(2, 16, 30), 45),
		icsEvent("m1", "Massage", day(3, 10, 0), 60),
	))
	synced, err := e.calendarsAPI.SyncImportedCalendars(ctx, calendarsv1.SyncImportedCalendarsRequest_builder{}.Build())
	if err != nil {
		t.Fatalf("SyncImportedCalendars: %v", err)
	}
	if got := synced.GetCalendars(); len(got) != 1 || got[0].GetEventCount() != 2 {
		t.Errorf("got calendars %v after syncing, want the one with 2 events", got)
	}
	if got := list("", ""); len(got) != 2 || !strings.Contains(got[1], "10:00-11:00 Massage") {
		t.Errorf("got events %v, want the physio and the new massage", got)
	}

	// A failed fetch keeps the events, and says why.
	e.calendarFiles.set("/physio.ics", "500")
	synced, err = e.calendarsAPI.SyncImportedCalendars(ctx, calendarsv1.SyncImportedCalendarsRequest_builder{}.Build())
	if err != nil {
		t.Fatalf("SyncImportedCalendars: %v", err)
	}
	if got := synced.GetCalendars()[0]; got.GetEventCount() != 2 || !strings.Contains(got.GetFetchError(), "500") || strings.Contains(got.GetFetchError(), e.calendarFiles.srv.URL) {
		t.Errorf("got calendar %v after a failed fetch, want its 2 events and why, without the link", got)
	}

	// Another user sees none of it.
	other := calendarsv1connect.NewCalendarServiceClient(connect.NewClient(connecthttp.NewTransport(e.srv.Client(), e.srv.URL), bearerInterceptor(e.otherToken)))
	otherEvents, err := other.ListCalendarEvents(ctx, calendarsv1.ListCalendarEventsRequest_builder{}.Build())
	if err != nil || len(otherEvents.GetEvents()) != 0 {
		t.Errorf("got %v, %v for another user, want no events", otherEvents, err)
	}

	// At most 10 calendars.
	empty := e.calendarFiles.set("/empty.ics", icsCalendar())
	for i := range 9 {
		if _, err := create(e.calendarsSession, fmt.Sprintf("Empty %d", i), empty); err != nil {
			t.Fatalf("CreateImportedCalendar: %v", err)
		}
	}
	if _, err := create(e.calendarsSession, "One too many", empty); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Errorf("got %v adding an 11th calendar, want RESOURCE_EXHAUSTED", err)
	}

	// Removing a calendar removes its events.
	if _, err := e.calendarsSession.DeleteImportedCalendar(ctx, calendarsv1.DeleteImportedCalendarRequest_builder{Id: cal.GetId()}.Build()); err != nil {
		t.Fatalf("DeleteImportedCalendar: %v", err)
	}
	if got := list("", ""); len(got) != 0 {
		t.Errorf("got events %v after removing the calendar, want none", got)
	}
	if _, err := e.calendarsSession.DeleteImportedCalendar(ctx, calendarsv1.DeleteImportedCalendarRequest_builder{Id: cal.GetId()}.Build()); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("got %v removing it again, want NOT_FOUND", err)
	}
}
