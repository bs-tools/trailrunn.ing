// Package calendar imports users' other calendars, like their physio
// appointments, from iCalendar links, so their training is planned around
// them.
package calendar

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/errreport"
	"github.com/bs-tools/trailrunn.ing/internal/icalendar"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
	"gitlab.com/greyxor/slogor"
)

// Repository stores imported calendars and their events.
type Repository interface {
	CreateImportedCalendar(ctx context.Context, c *plans.ImportedCalendar) (*plans.ImportedCalendar, error)
	CountImportedCalendars(ctx context.Context, userID pgtype.UUID) (int, error)
	ListImportedCalendars(ctx context.Context, userID pgtype.UUID) ([]*plans.ImportedCalendar, error)
	GetImportedCalendar(ctx context.Context, userID, id pgtype.UUID) (*plans.ImportedCalendar, error)
	ListAllImportedCalendars(ctx context.Context) ([]*plans.ImportedCalendar, error)
	DeleteImportedCalendar(ctx context.Context, userID, id pgtype.UUID) error
	SetCalendarEvents(ctx context.Context, c *plans.ImportedCalendar, at time.Time, events []*plans.CalendarEvent) error
	FailCalendarFetch(ctx context.Context, c *plans.ImportedCalendar, at time.Time, reason string) error
	ListCalendarEvents(ctx context.Context, userID pgtype.UUID, start, end time.Time) ([]*plans.CalendarEvent, error)
	UserTimeZone(ctx context.Context, userID pgtype.UUID) (*time.Location, error)
}

const (
	// pastDays and futureDays are the window of events kept, around today:
	// enough past to judge recovery from a treatment, and enough future
	// to plan a training block around.
	pastDays   = 30
	futureDays = 120
	// maxEvents bounds the events kept of a calendar, so a busy shared
	// calendar can't fill the database. 120 days of a full work calendar
	// is under a thousand.
	maxEvents = 2000
	// fetchTimeout bounds fetching and storing one calendar.
	fetchTimeout = 30 * time.Second
)

// Syncer fetches users' imported calendars.
type Syncer struct {
	log    *slog.Logger
	report *errreport.Reporter
	repo   Repository
	client *http.Client
	nowFn  func() time.Time
}

// NewSyncer creates a Syncer fetching calendars with client, which must
// only connect to public addresses, like icalendar.NewClient's.
func NewSyncer(log *slog.Logger, report *errreport.Reporter, repo Repository, client *http.Client) *Syncer {
	return &Syncer{log: log, report: report, repo: repo, client: client, nowFn: time.Now}
}

// read fetches a calendar link and reads its events in the window around
// now. Its errors are meant for the user.
func (s *Syncer) read(ctx context.Context, userID pgtype.UUID, link string) ([]*plans.CalendarEvent, error) {
	loc, err := s.repo.UserTimeZone(ctx, userID)
	if err != nil {
		return nil, err
	}
	data, err := icalendar.Fetch(ctx, s.client, link)
	if err != nil {
		return nil, err
	}
	now := s.nowFn()
	read, err := icalendar.Read(bytes.NewReader(data), loc, now.AddDate(0, 0, -pastDays), now.AddDate(0, 0, futureDays), maxEvents)
	if err != nil {
		return nil, errors.New("the link isn't an iCalendar (.ics) calendar; copy the calendar's iCal or subscription link")
	}
	events := make([]*plans.CalendarEvent, len(read))
	for i, e := range read {
		events[i] = &plans.CalendarEvent{Summary: truncate(e.Summary, 200), Location: truncate(e.Location, 200), Start: e.Start, End: e.End, AllDay: e.AllDay}
	}
	return events, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// fetch fetches a calendar and replaces its events, or records why it
// failed, keeping the events it had. It only returns an error if
// recording failed.
func (s *Syncer) fetch(ctx context.Context, c *plans.ImportedCalendar) error {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	events, err := s.read(ctx, c.UserID, c.URL)
	if err != nil {
		s.log.InfoContext(ctx, "Failed to fetch an imported calendar", slog.String("calendar_id", store.UUIDToString(c.ID)), slogor.Err(err))
		return s.repo.FailCalendarFetch(ctx, c, s.nowFn(), err.Error())
	}
	return s.repo.SetCalendarEvents(ctx, c, s.nowFn(), events)
}

// Create imports a calendar, after checking its link is a calendar that
// can be read: the error says why it isn't otherwise.
func (s *Syncer) Create(ctx context.Context, c *plans.ImportedCalendar) (*plans.ImportedCalendar, error) {
	fetchCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	events, err := s.read(fetchCtx, c.UserID, c.URL)
	if err != nil {
		return nil, &linkError{err}
	}
	created, err := s.repo.CreateImportedCalendar(ctx, c)
	if err != nil {
		return nil, err
	}
	if err := s.repo.SetCalendarEvents(ctx, created, s.nowFn(), events); err != nil {
		return nil, err
	}
	return created, nil
}

// linkError is a calendar link that can't be read, for the user to fix.
type linkError struct{ err error }

func (e *linkError) Error() string { return e.err.Error() }
func (e *linkError) Unwrap() error { return e.err }

// SyncUser fetches the user's calendars.
func (s *Syncer) SyncUser(ctx context.Context, userID pgtype.UUID) error {
	calendars, err := s.repo.ListImportedCalendars(ctx, userID)
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range calendars {
		errs = append(errs, s.fetch(ctx, c))
	}
	return errors.Join(errs...)
}

// SyncDue fetches every user's calendars, for running from a scheduler.
func (s *Syncer) SyncDue(ctx context.Context) error {
	calendars, err := s.repo.ListAllImportedCalendars(ctx)
	if err != nil {
		return err
	}
	for _, c := range calendars {
		if ctx.Err() != nil {
			return nil
		}
		if err := s.fetch(ctx, c); err != nil {
			s.report.Report(ctx, "Failed to record an imported calendar's fetch, retrying within the hour", err,
				slog.String("calendar_id", store.UUIDToString(c.ID)))
		}
	}
	return nil
}

// backgroundSyncInterval is how often a server without a scheduler fetches
// the calendars, as often as the scheduled sync runs.
const backgroundSyncInterval = time.Hour

// RunBackground fetches every calendar every backgroundSyncInterval until
// ctx is done, for servers that run between requests, unlike Cloud Run.
func (s *Syncer) RunBackground(ctx context.Context) {
	ticker := time.NewTicker(backgroundSyncInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.SyncDue(ctx); err != nil && ctx.Err() == nil {
				s.report.Report(ctx, "Background calendar fetch failed, retrying within the hour", err)
			}
		}
	}
}
