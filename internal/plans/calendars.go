package plans

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/plans/internal/gen"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ImportedCalendar is a calendar the user imports from an iCalendar link,
// like their physiotherapist's appointments, so training is planned around
// its events.
type ImportedCalendar struct {
	ID     pgtype.UUID
	UserID pgtype.UUID
	Name   string
	// The calendar's https link, a credential for links like Google
	// Calendar's secret address.
	URL string
	// When the calendar was last fetched, zero if never.
	FetchTime time.Time
	// Why the last fetch failed, empty if it didn't.
	FetchError string
	// How many events of the calendar are kept, only set when listing.
	EventCount int
}

// CalendarEvent is an event of an imported calendar.
type CalendarEvent struct {
	CalendarID pgtype.UUID
	// The name of the event's calendar, only set when listing.
	CalendarName string
	Summary      string
	Location     string
	// The event's start and exclusive end. All-day events start and end at
	// midnight in UTC, on their dates.
	Start, End time.Time
	AllDay     bool
}

func timestampFromPG(t pgtype.Timestamptz) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return t.Time
}

func timestampToPG(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()}
}

func importedCalendarFromDB(row *gen.ImportedCalendar) *ImportedCalendar {
	return &ImportedCalendar{
		ID:         row.ID,
		UserID:     row.UserID,
		Name:       row.Name,
		URL:        row.URL,
		FetchTime:  timestampFromPG(row.FetchTime),
		FetchError: row.FetchError,
	}
}

// CreateImportedCalendar adds a calendar to import to the user's.
func (r *Repository) CreateImportedCalendar(ctx context.Context, c *ImportedCalendar) (*ImportedCalendar, error) {
	row, err := r.q.InsertImportedCalendar(ctx, &gen.InsertImportedCalendarParams{UserID: c.UserID, Name: c.Name, URL: c.URL})
	if err != nil {
		return nil, fmt.Errorf("failed to create imported calendar: %w", err)
	}
	return importedCalendarFromDB(row), nil
}

// CountImportedCalendars counts the user's imported calendars.
func (r *Repository) CountImportedCalendars(ctx context.Context, userID pgtype.UUID) (int, error) {
	n, err := r.q.CountImportedCalendars(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("failed to count imported calendars: %w", err)
	}
	return int(n), nil
}

// ListImportedCalendars lists the user's imported calendars, oldest first,
// with how many events each has.
func (r *Repository) ListImportedCalendars(ctx context.Context, userID pgtype.UUID) ([]*ImportedCalendar, error) {
	rows, err := r.q.ListImportedCalendars(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list imported calendars: %w", err)
	}
	result := make([]*ImportedCalendar, len(rows))
	for i, row := range rows {
		result[i] = &ImportedCalendar{
			ID:         row.ID,
			UserID:     row.UserID,
			Name:       row.Name,
			URL:        row.URL,
			FetchTime:  timestampFromPG(row.FetchTime),
			FetchError: row.FetchError,
			EventCount: int(row.EventCount),
		}
	}
	return result, nil
}

// GetImportedCalendar gets one of the user's imported calendars. It
// returns store.ErrNotFound if they have no such calendar.
func (r *Repository) GetImportedCalendar(ctx context.Context, userID, id pgtype.UUID) (*ImportedCalendar, error) {
	row, err := r.q.GetImportedCalendar(ctx, &gen.GetImportedCalendarParams{ID: id, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get imported calendar: %w", err)
	}
	return importedCalendarFromDB(row), nil
}

// ListAllImportedCalendars lists every user's imported calendars, for the
// scheduled fetch.
func (r *Repository) ListAllImportedCalendars(ctx context.Context) ([]*ImportedCalendar, error) {
	rows, err := r.q.ListAllImportedCalendars(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list imported calendars: %w", err)
	}
	result := make([]*ImportedCalendar, len(rows))
	for i, row := range rows {
		result[i] = importedCalendarFromDB(row)
	}
	return result, nil
}

// DeleteImportedCalendar deletes one of the user's imported calendars,
// with its events. It returns store.ErrNotFound if they have no such
// calendar.
func (r *Repository) DeleteImportedCalendar(ctx context.Context, userID, id pgtype.UUID) error {
	n, err := r.q.DeleteImportedCalendar(ctx, &gen.DeleteImportedCalendarParams{ID: id, UserID: userID})
	if err != nil {
		return fmt.Errorf("failed to delete imported calendar: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// SetCalendarEvents replaces the events of an imported calendar with those
// just fetched, and records the fetch.
func (r *Repository) SetCalendarEvents(ctx context.Context, c *ImportedCalendar, at time.Time, events []*CalendarEvent) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback(context.Background())
	q := r.q.WithTx(tx)
	if err := q.DeleteCalendarEvents(ctx, c.ID); err != nil {
		return fmt.Errorf("failed to delete calendar events: %w", err)
	}
	if len(events) > 0 {
		params := &gen.InsertCalendarEventsParams{CalendarID: c.ID, UserID: c.UserID}
		for _, e := range events {
			params.Summaries = append(params.Summaries, e.Summary)
			params.Locations = append(params.Locations, e.Location)
			params.StartTimes = append(params.StartTimes, timestampToPG(e.Start))
			params.EndTimes = append(params.EndTimes, timestampToPG(e.End))
			params.AllDays = append(params.AllDays, e.AllDay)
		}
		if err := q.InsertCalendarEvents(ctx, params); err != nil {
			return fmt.Errorf("failed to insert calendar events: %w", err)
		}
	}
	if err := q.FinishCalendarFetch(ctx, &gen.FinishCalendarFetchParams{
		ID: c.ID, UserID: c.UserID, FetchTime: timestampToPG(at),
	}); err != nil {
		return fmt.Errorf("failed to record calendar fetch: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

// FailCalendarFetch records why fetching an imported calendar failed,
// keeping its events from the last fetch that worked.
func (r *Repository) FailCalendarFetch(ctx context.Context, c *ImportedCalendar, at time.Time, reason string) error {
	if err := r.q.FinishCalendarFetch(ctx, &gen.FinishCalendarFetchParams{
		ID: c.ID, UserID: c.UserID, FetchTime: timestampToPG(at), FetchError: reason,
	}); err != nil {
		return fmt.Errorf("failed to record calendar fetch: %w", err)
	}
	return nil
}

// ListCalendarEvents lists the user's imported events overlapping [start,
// end), by start.
func (r *Repository) ListCalendarEvents(ctx context.Context, userID pgtype.UUID, start, end time.Time) ([]*CalendarEvent, error) {
	rows, err := r.q.ListCalendarEvents(ctx, &gen.ListCalendarEventsParams{
		UserID: userID, StartTime: timestampToPG(start), EndTime: timestampToPG(end),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list calendar events: %w", err)
	}
	result := make([]*CalendarEvent, len(rows))
	for i, row := range rows {
		result[i] = &CalendarEvent{
			CalendarID:   row.CalendarID,
			CalendarName: row.CalendarName,
			Summary:      row.Summary,
			Location:     row.Location,
			Start:        timestampFromPG(row.StartTime),
			End:          timestampFromPG(row.EndTime),
			AllDay:       row.AllDay,
		}
	}
	return result, nil
}

// UserTimeZone returns the time zone the user lives in, UTC if unknown.
func (r *Repository) UserTimeZone(ctx context.Context, userID pgtype.UUID) (*time.Location, error) {
	name, err := r.q.GetUserTimeZone(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.UTC, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get time zone: %w", err)
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "" {
		return time.UTC, nil
	}
	return loc, nil
}
