package calendar

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/bs-tools/trailrunn.ing/internal/authn"
	"github.com/bs-tools/trailrunn.ing/internal/errreport"
	calendarsv1 "github.com/bs-tools/trailrunn.ing/internal/gen/calendars/v1"
	"github.com/bs-tools/trailrunn.ing/internal/gen/calendars/v1/calendarsv1connect"
	"github.com/bs-tools/trailrunn.ing/internal/icalendar"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var _ calendarsv1connect.CalendarServiceHandler = (*Service)(nil)

const (
	// maxCalendars bounds the calendars a user imports, each fetched every
	// hour.
	maxCalendars = 10
	// maxNameLength bounds calendar names, in characters.
	maxNameLength = 100
	// defaultListDays is how many days ListCalendarEvents lists by default.
	defaultListDays = 14
)

// Service implements the CalendarService.
type Service struct {
	report *errreport.Reporter
	repo   Repository
	syncer *Syncer
}

// NewService creates a Service.
func NewService(report *errreport.Reporter, repo Repository, syncer *Syncer) *Service {
	return &Service{report: report, repo: repo, syncer: syncer}
}

func (s *Service) internal(ctx context.Context, what string, err error) error {
	s.report.Report(ctx, "Failed to "+what, err)
	return connect.NewError(connect.CodeInternal, "failed to "+what+"; try again").WithCause(err)
}

func (s *Service) ListImportedCalendars(ctx context.Context, req *calendarsv1.ListImportedCalendarsRequest) (*calendarsv1.ListImportedCalendarsResponse, error) {
	userID, ok := authn.GetUserID(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	calendars, err := s.list(ctx, userID)
	if err != nil {
		return nil, err
	}
	return calendarsv1.ListImportedCalendarsResponse_builder{Calendars: calendars}.Build(), nil
}

func (s *Service) list(ctx context.Context, userID pgtype.UUID) ([]*calendarsv1.ImportedCalendar, error) {
	calendars, err := s.repo.ListImportedCalendars(ctx, userID)
	if err != nil {
		return nil, s.internal(ctx, "list imported calendars", err)
	}
	result := make([]*calendarsv1.ImportedCalendar, len(calendars))
	for i, c := range calendars {
		result[i] = calendarToProto(c)
	}
	return result, nil
}

func calendarToProto(c *plans.ImportedCalendar) *calendarsv1.ImportedCalendar {
	var host string
	if u, err := url.Parse(c.URL); err == nil {
		host = u.Hostname()
	}
	b := calendarsv1.ImportedCalendar_builder{
		Id:         store.UUIDToString(c.ID),
		Name:       c.Name,
		Host:       host,
		FetchError: c.FetchError,
		EventCount: int32(c.EventCount),
	}
	if !c.FetchTime.IsZero() {
		b.FetchTime = timestamppb.New(c.FetchTime)
	}
	return b.Build()
}

func (s *Service) CreateImportedCalendar(ctx context.Context, req *calendarsv1.CreateImportedCalendarRequest) (*calendarsv1.CreateImportedCalendarResponse, error) {
	// Links like Google Calendar's secret address are credentials, so only
	// the web app's session may add them.
	user, err := authn.GetSessionUser(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.GetName())
	if name == "" || utf8.RuneCountInString(name) > maxNameLength {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "name is required, at most %d characters, like \"Physio\"", maxNameLength)
	}
	link, err := icalendar.ParseURL(req.GetUrl())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	n, err := s.repo.CountImportedCalendars(ctx, user.ID())
	if err != nil {
		return nil, s.internal(ctx, "count imported calendars", err)
	}
	if n >= maxCalendars {
		return nil, connect.Errorf(connect.CodeResourceExhausted, "at most %d calendars can be imported; remove one first", maxCalendars)
	}
	created, err := s.syncer.Create(ctx, &plans.ImportedCalendar{UserID: user.ID(), Name: name, URL: link})
	if err != nil {
		if _, ok := errors.AsType[*linkError](err); ok {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		return nil, s.internal(ctx, "import the calendar", err)
	}
	// Listed again for its event count.
	calendars, err := s.repo.ListImportedCalendars(ctx, user.ID())
	if err != nil {
		return nil, s.internal(ctx, "list imported calendars", err)
	}
	for _, c := range calendars {
		if c.ID == created.ID {
			created = c
		}
	}
	return calendarsv1.CreateImportedCalendarResponse_builder{Calendar: calendarToProto(created)}.Build(), nil
}

func (s *Service) DeleteImportedCalendar(ctx context.Context, req *calendarsv1.DeleteImportedCalendarRequest) (*calendarsv1.DeleteImportedCalendarResponse, error) {
	user, err := authn.GetSessionUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := store.StringToUUID(req.GetId())
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid calendar ID: %v", err)
	}
	if err := s.repo.DeleteImportedCalendar(ctx, user.ID(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, "calendar not found")
		}
		return nil, s.internal(ctx, "delete the imported calendar", err)
	}
	return &calendarsv1.DeleteImportedCalendarResponse{}, nil
}

func (s *Service) SyncImportedCalendars(ctx context.Context, req *calendarsv1.SyncImportedCalendarsRequest) (*calendarsv1.SyncImportedCalendarsResponse, error) {
	userID, ok := authn.GetUserID(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	// Why a calendar failed is in its fetch_error.
	if err := s.syncer.SyncUser(ctx, userID); err != nil {
		return nil, s.internal(ctx, "fetch the imported calendars", err)
	}
	calendars, err := s.list(ctx, userID)
	if err != nil {
		return nil, err
	}
	return calendarsv1.SyncImportedCalendarsResponse_builder{Calendars: calendars}.Build(), nil
}

func (s *Service) ListCalendarEvents(ctx context.Context, req *calendarsv1.ListCalendarEventsRequest) (*calendarsv1.ListCalendarEventsResponse, error) {
	userID, ok := authn.GetUserID(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	loc, err := s.repo.UserTimeZone(ctx, userID)
	if err != nil {
		return nil, s.internal(ctx, "get the time zone", err)
	}
	now := s.syncer.nowFn().In(loc)
	startDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if req.GetStartDate() != "" {
		if startDate, err = store.ParseDate(req.GetStartDate()); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "start_date must be YYYY-MM-DD: %v", err)
		}
	}
	endDate := startDate.AddDate(0, 0, defaultListDays)
	if req.GetEndDate() != "" {
		if endDate, err = store.ParseDate(req.GetEndDate()); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "end_date must be YYYY-MM-DD: %v", err)
		}
	}
	if endDate.Before(startDate) || endDate.After(startDate.AddDate(0, 0, futureDays)) {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "end_date must be on or after start_date, and at most %d days after it", futureDays)
	}
	// The window in the user's zone, and the dates of all-day events,
	// which are midnights in UTC.
	start := time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, loc)
	end := time.Date(endDate.Year(), endDate.Month(), endDate.Day()+1, 0, 0, 0, 0, loc)
	afterEnd := endDate.AddDate(0, 0, 1)
	events, err := s.repo.ListCalendarEvents(ctx, userID, minTime(start, startDate), maxTime(end, afterEnd))
	if err != nil {
		return nil, s.internal(ctx, "list calendar events", err)
	}
	var result []*calendarsv1.CalendarEvent
	for _, e := range events {
		if e.AllDay {
			if !e.Start.Before(afterEnd) || !e.End.After(startDate) {
				continue
			}
		} else if !e.Start.Before(end) || !e.End.After(start) {
			continue
		}
		result = append(result, eventToProto(e, loc))
	}
	return calendarsv1.ListCalendarEventsResponse_builder{Events: result}.Build(), nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// eventToProto converts an event, with its local dates and times in loc.
func eventToProto(e *plans.CalendarEvent, loc *time.Location) *calendarsv1.CalendarEvent {
	b := calendarsv1.CalendarEvent_builder{
		CalendarId:   store.UUIDToString(e.CalendarID),
		CalendarName: e.CalendarName,
		Summary:      e.Summary,
		Location:     e.Location,
		AllDay:       e.AllDay,
	}
	if e.AllDay {
		b.Date = store.FormatDate(e.Start.UTC())
		b.EndDate = store.FormatDate(e.End.UTC().AddDate(0, 0, -1))
		if b.EndDate < b.Date {
			b.EndDate = b.Date
		}
		return b.Build()
	}
	start, end := e.Start.In(loc), e.End.In(loc)
	b.Date = store.FormatDate(start)
	b.StartLocalTime = start.Format("15:04")
	b.EndLocalTime = end.Format("15:04")
	b.StartTime = timestamppb.New(e.Start)
	b.EndTime = timestamppb.New(e.End)
	// An event ending at midnight ends on the day before.
	lastInstant := end
	if end.After(start) {
		lastInstant = end.Add(-time.Nanosecond)
	}
	b.EndDate = store.FormatDate(lastInstant)
	return b.Build()
}
