// Package intervals syncs users' planned indoor rides to their
// intervals.icu calendars, from which intervals.icu sends them to Zwift.
package intervals

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/errreport"
	"github.com/bs-tools/trailrunn.ing/internal/intervals"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
	"gitlab.com/greyxor/slogor"
)

// Client is intervals.icu's API.
type Client interface {
	Athlete(ctx context.Context, apiKey string) (*intervals.Athlete, error)
	UpsertEvents(ctx context.Context, apiKey string, events []*intervals.Event) ([]*intervals.Event, error)
	DeleteEvents(ctx context.Context, apiKey string, ids []int64) error
}

// Repository stores intervals.icu connections and the rides put on them,
// and lists the users' workouts.
type Repository interface {
	SetIntervalsConnection(ctx context.Context, c *plans.IntervalsConnection) (*plans.IntervalsConnection, error)
	GetIntervalsConnection(ctx context.Context, userID pgtype.UUID) (*plans.IntervalsConnection, error)
	ListIntervalsConnections(ctx context.Context) ([]*plans.IntervalsConnection, error)
	UpdateIntervalsAthlete(ctx context.Context, c *plans.IntervalsConnection) error
	FinishIntervalsSync(ctx context.Context, userID pgtype.UUID, at time.Time, message string) error
	DeleteIntervalsConnection(ctx context.Context, userID pgtype.UUID) error
	ListIntervalsEvents(ctx context.Context, userID pgtype.UUID) ([]*plans.IntervalsEvent, error)
	SetIntervalsEvent(ctx context.Context, userID pgtype.UUID, e *plans.IntervalsEvent) error
	RemoveIntervalsEvent(ctx context.Context, userID, id pgtype.UUID) error
	ListUserWorkouts(ctx context.Context, userID pgtype.UUID, startDate, endDate time.Time) ([]*plans.Workout, error)
}

const (
	// calendarDays is how many days ahead rides are put on intervals.icu.
	// intervals.icu sends the coming week's to Zwift itself; two weeks
	// show the rider what's next on intervals.icu too.
	calendarDays = 13
	// pastDays is how many days a ride's record is kept after its date, in
	// UTC, as today in UTC can be tomorrow for riders west of Greenwich.
	// Past rides stay on intervals.icu, which pairs them with the
	// activities done for them, so only their record here is forgotten.
	pastDays = 1
	// eventType is intervals.icu's sport of indoor rides, which Zwift
	// accepts.
	eventType = "VirtualRide"
	// uidPrefix starts the uid of the events, which identifies them on
	// intervals.icu to update them in place.
	uidPrefix = "trailrunn.ing-"
)

// Messages of the last sync, shown to the user.
const (
	messageUnauthorized = "intervals.icu rejected the API key; connect intervals.icu again with a new key."
	messageFailed       = "Putting rides on intervals.icu failed; it's retried within the hour."
	messageRateLimited  = "intervals.icu's rate limit was reached; it's retried within the hour."
)

// Syncer puts users' indoor rides on their intervals.icu calendars.
type Syncer struct {
	log    *slog.Logger
	report *errreport.Reporter
	client Client
	repo   Repository
	nowFn  func() time.Time
	// A *sync.Mutex per user, held while putting their rides on
	// intervals.icu, so a change and the scheduled sync don't overlap. The
	// server runs as one instance, so a local lock is enough.
	locks sync.Map
}

// NewSyncer creates a Syncer.
func NewSyncer(log *slog.Logger, report *errreport.Reporter, client Client, repo Repository) *Syncer {
	return &Syncer{log: log, report: report, client: client, repo: repo, nowFn: time.Now}
}

// ErrInvalidKey is returned by Connect when intervals.icu rejects the key.
var ErrInvalidKey = errors.New("intervals.icu rejected the API key")

// Connect connects the user's intervals.icu account with its API key, and
// puts their upcoming rides on it. A failure to put the rides there is
// recorded in the connection's message, not returned.
func (s *Syncer) Connect(ctx context.Context, userID pgtype.UUID, apiKey string) error {
	athlete, err := s.client.Athlete(ctx, apiKey)
	if errors.Is(err, intervals.ErrUnauthorized) {
		return ErrInvalidKey
	}
	if err != nil {
		return err
	}
	// The rides of another account stay where they are: their key is gone.
	if old, err := s.repo.GetIntervalsConnection(ctx, userID); err == nil && old.AthleteID != athlete.ID {
		if err := s.repo.DeleteIntervalsConnection(ctx, userID); err != nil {
			return err
		}
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	conn, err := s.repo.SetIntervalsConnection(ctx, &plans.IntervalsConnection{
		UserID:              userID,
		AthleteID:           athlete.ID,
		APIKey:              apiKey,
		AthleteName:         athlete.Name,
		ZwiftConnected:      athlete.ZwiftUserID != "",
		ZwiftUploadWorkouts: athlete.ZwiftUploadWorkouts,
	})
	if err != nil {
		return err
	}
	if err := s.sync(ctx, conn, false); err != nil {
		s.log.WarnContext(ctx, "Failed to sync a new intervals.icu connection", slogor.Err(err))
	}
	return nil
}

// SyncUser puts the user's upcoming rides on their intervals.icu calendar.
// It returns store.ErrNotFound without a connection.
func (s *Syncer) SyncUser(ctx context.Context, userID pgtype.UUID) error {
	conn, err := s.repo.GetIntervalsConnection(ctx, userID)
	if err != nil {
		return err
	}
	return s.sync(ctx, conn, true)
}

// sync puts the user's upcoming rides on intervals.icu and records what it
// did. With refresh, it first gets what intervals.icu says about the
// athlete, so the status shows whether Zwift is connected.
func (s *Syncer) sync(ctx context.Context, conn *plans.IntervalsConnection, refresh bool) error {
	var err error
	if refresh {
		err = s.refreshAthlete(ctx, conn)
	}
	var message string
	if err == nil {
		message, err = s.syncRides(ctx, conn)
	}
	switch {
	case errors.Is(err, intervals.ErrUnauthorized):
		message = messageUnauthorized
	case errors.Is(err, intervals.ErrRateLimited):
		message = messageRateLimited
	case err != nil:
		message = messageFailed
	default:
		message = strings.TrimSpace(message + " " + zwiftHint(conn))
	}
	if recordErr := s.repo.FinishIntervalsSync(ctx, conn.UserID, s.nowFn(), message); recordErr != nil {
		return errors.Join(err, recordErr)
	}
	return err
}

// zwiftHint tells the user what's missing for the rides to reach Zwift,
// empty if nothing is.
func zwiftHint(conn *plans.IntervalsConnection) string {
	switch {
	case !conn.ZwiftConnected:
		return "Connect Zwift in your intervals.icu settings for the rides to reach Zwift."
	case !conn.ZwiftUploadWorkouts:
		return "Turn on uploading planned workouts in the Zwift section of your intervals.icu settings for the rides to reach Zwift."
	}
	return ""
}

// refreshAthlete records what intervals.icu says about the athlete now.
func (s *Syncer) refreshAthlete(ctx context.Context, conn *plans.IntervalsConnection) error {
	athlete, err := s.client.Athlete(ctx, conn.APIKey)
	if err != nil {
		return err
	}
	changed := athlete.Name != conn.AthleteName || (athlete.ZwiftUserID != "") != conn.ZwiftConnected ||
		athlete.ZwiftUploadWorkouts != conn.ZwiftUploadWorkouts
	if !changed {
		return nil
	}
	conn.AthleteName = athlete.Name
	conn.ZwiftConnected = athlete.ZwiftUserID != ""
	conn.ZwiftUploadWorkouts = athlete.ZwiftUploadWorkouts
	return s.repo.UpdateIntervalsAthlete(ctx, conn)
}

// lock locks the rides put on a user's intervals.icu calendar, and returns
// the function unlocking it.
func (s *Syncer) lock(userID pgtype.UUID) func() {
	lock, _ := s.locks.LoadOrStore(userID, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	return lock.(*sync.Mutex).Unlock
}

// syncRides puts the user's indoor rides of the coming days on their
// intervals.icu calendar, updating those that changed and removing those
// deleted, moved away or no longer rides, and returns what it did. Rides
// that didn't change, or that are done, aren't sent again. It's one
// request to put rides there and one to remove them.
func (s *Syncer) syncRides(ctx context.Context, conn *plans.IntervalsConnection) (string, error) {
	unlock := s.lock(conn.UserID)
	defer unlock()
	today := s.nowFn().UTC().Truncate(24 * time.Hour)
	end := today.AddDate(0, 0, calendarDays)
	workouts, err := s.repo.ListUserWorkouts(ctx, conn.UserID, today, end)
	if err != nil {
		return "", err
	}
	onIntervals, err := s.repo.ListIntervalsEvents(ctx, conn.UserID)
	if err != nil {
		return "", err
	}
	byWorkout := map[pgtype.UUID]*plans.IntervalsEvent{}
	var stale []*plans.IntervalsEvent
	for _, e := range onIntervals {
		switch {
		case !e.WorkoutID.Valid:
			// The workout was deleted.
			stale = append(stale, e)
		case e.WorkoutDate.Before(today.AddDate(0, 0, -pastDays)):
			// Past rides stay on intervals.icu, as the record of what was
			// planned.
			if err := s.repo.RemoveIntervalsEvent(ctx, conn.UserID, e.ID); err != nil {
				return "", err
			}
		case e.WorkoutDate.After(end):
			// Ones moved further ahead are removed until they're near
			// again.
			stale = append(stale, e)
		default:
			byWorkout[e.WorkoutID] = e
		}
	}
	keep := map[pgtype.UUID]bool{}
	var send []*intervals.Event
	var sendWorkouts []*plans.Workout
	var hashes []string
	for _, w := range workouts {
		if !w.IsIndoorRide() {
			continue
		}
		existing := byWorkout[w.ID]
		if w.Log != nil || w.CompletedActivityID.Valid {
			// Done: what was planned stays as it was, paired with the
			// ride.
			keep[w.ID] = true
			continue
		}
		event, err := rideEvent(w)
		if err != nil {
			return "", err
		}
		hash := contentHash(event)
		keep[w.ID] = true
		if existing != nil && existing.ContentHash == hash {
			continue
		}
		send = append(send, event)
		sendWorkouts = append(sendWorkouts, w)
		hashes = append(hashes, hash)
	}
	for id, e := range byWorkout {
		if !keep[id] {
			stale = append(stale, e)
		}
	}
	if len(send) > 0 {
		sent, err := s.client.UpsertEvents(ctx, conn.APIKey, send)
		if err != nil {
			return "", err
		}
		for i, e := range sent {
			if err := s.repo.SetIntervalsEvent(ctx, conn.UserID, &plans.IntervalsEvent{
				WorkoutID: sendWorkouts[i].ID, EventID: e.ID, ContentHash: hashes[i],
			}); err != nil {
				return "", err
			}
		}
	}
	if len(stale) > 0 {
		ids := make([]int64, len(stale))
		for i, e := range stale {
			ids[i] = e.EventID
		}
		if err := s.client.DeleteEvents(ctx, conn.APIKey, ids); err != nil {
			return "", err
		}
		for _, e := range stale {
			if err := s.repo.RemoveIntervalsEvent(ctx, conn.UserID, e.ID); err != nil {
				return "", err
			}
		}
	}
	if len(send) == 0 && len(stale) == 0 {
		return "intervals.icu is up to date.", nil
	}
	return fmt.Sprintf("Put %d rides on intervals.icu and removed %d.", len(send), len(stale)), nil
}

// unsafeFilenameChars are replaced in the names of workout files.
var unsafeFilenameChars = regexp.MustCompile(`[^\p{L}\p{N} ._-]+`)

// rideEvent is an indoor ride as an event on intervals.icu, with its steps
// as a Zwift workout file, which intervals.icu reads them from.
func rideEvent(w *plans.Workout) (*intervals.Event, error) {
	name := w.Title
	if name == "" {
		name = "Indoor ride"
	}
	blocks := w.RideBlocks()
	var file bytes.Buffer
	if err := plans.WriteZWO(&file, name, w.Description, blocks); err != nil {
		return nil, err
	}
	filename := strings.TrimSpace(unsafeFilenameChars.ReplaceAllString(name, "-"))
	if filename == "" {
		filename = "Indoor ride"
	}
	return &intervals.Event{
		Category:          "WORKOUT",
		StartDateLocal:    w.Date.Format(time.DateOnly) + "T00:00:00",
		Type:              eventType,
		Name:              name,
		Description:       w.Description,
		MovingTimeSeconds: plans.RideDurationSeconds(blocks),
		Indoor:            true,
		UID:               uidPrefix + store.UUIDToString(w.ID),
		Filename:          filename + ".zwo",
		FileContents:      file.String(),
	}, nil
}

// contentHash hashes what's sent of a ride, to send it again only when it
// changes.
func contentHash(e *intervals.Event) string {
	data, _ := json.Marshal(e)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SyncDue syncs every connection, for running from a scheduler.
func (s *Syncer) SyncDue(ctx context.Context) error {
	conns, err := s.repo.ListIntervalsConnections(ctx)
	if err != nil {
		return err
	}
	for _, conn := range conns {
		if ctx.Err() != nil {
			return nil
		}
		if err := s.sync(ctx, conn, true); err != nil && !errors.Is(err, intervals.ErrUnauthorized) {
			// A rejected key is the user's to fix, as the message says.
			s.report.Report(ctx, "Scheduled intervals.icu sync failed, retrying within the hour", err,
				slog.String("user_id", store.UUIDToString(conn.UserID)))
		}
	}
	return nil
}

// backgroundSyncInterval is how often a server without a scheduler syncs
// intervals.icu, as often as the scheduled sync runs.
const backgroundSyncInterval = time.Hour

// RunBackground syncs every connection every backgroundSyncInterval until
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
				s.report.Report(ctx, "Background intervals.icu sync failed, retrying within the hour", err)
			}
		}
	}
}

// Disconnect removes the upcoming rides put on the user's intervals.icu
// calendar, keeping past ones, and deletes the connection. The connection
// is deleted even if intervals.icu fails, so users can always disconnect.
// It returns store.ErrNotFound without a connection.
func (s *Syncer) Disconnect(ctx context.Context, userID pgtype.UUID) error {
	conn, err := s.repo.GetIntervalsConnection(ctx, userID)
	if err != nil {
		return err
	}
	unlock := s.lock(userID)
	defer unlock()
	if err := s.removeUpcoming(ctx, conn); err != nil && !errors.Is(err, intervals.ErrUnauthorized) {
		// Unauthorized means the key was deleted on intervals.icu already.
		s.report.Report(ctx, "Failed to remove rides from intervals.icu while disconnecting, leaving them there", err)
	}
	return s.repo.DeleteIntervalsConnection(ctx, userID)
}

// removeUpcoming removes the rides of today on, and of deleted workouts,
// from the user's intervals.icu calendar.
func (s *Syncer) removeUpcoming(ctx context.Context, conn *plans.IntervalsConnection) error {
	events, err := s.repo.ListIntervalsEvents(ctx, conn.UserID)
	if err != nil {
		return err
	}
	today := s.nowFn().UTC().Truncate(24 * time.Hour)
	var ids []int64
	for _, e := range events {
		if e.WorkoutDate.IsZero() || !e.WorkoutDate.Before(today) {
			ids = append(ids, e.EventID)
		}
	}
	return s.client.DeleteEvents(ctx, conn.APIKey, ids)
}

// workoutsChangedTimeout bounds putting changed rides on intervals.icu
// before responding to the change. Whatever doesn't finish is done by the
// next scheduled sync.
const workoutsChangedTimeout = 10 * time.Second

// WorkoutsChanged puts the user's changed rides on their intervals.icu
// calendar right away, if any of the dates are within its window, or
// unknown. It's a plan.WorkoutsChangedFunc.
func (s *Syncer) WorkoutsChanged(ctx context.Context, userID pgtype.UUID, dates []time.Time) {
	today := s.nowFn().UTC().Truncate(24 * time.Hour)
	inWindow := len(dates) == 0
	for _, d := range dates {
		// A ride moved away from the window is removed, so yesterday,
		// where today's rides may have moved from, counts too.
		if !d.Before(today.AddDate(0, 0, -pastDays)) && !d.After(today.AddDate(0, 0, calendarDays)) {
			inWindow = true
			break
		}
	}
	if !inWindow {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), workoutsChangedTimeout)
	defer cancel()
	conn, err := s.repo.GetIntervalsConnection(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return
	}
	if err != nil {
		s.report.Report(ctx, "Failed to get an intervals.icu connection, putting changed rides on it with the next sync", err)
		return
	}
	if err := s.sync(ctx, conn, false); err != nil {
		s.log.WarnContext(ctx, "Failed to put changed rides on intervals.icu, retrying with the next sync",
			slog.String("user_id", store.UUIDToString(userID)), slogor.Err(err))
	}
}
