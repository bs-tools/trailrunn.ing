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

// IntervalsConnection is a user's connection to their intervals.icu
// account, which passes the indoor rides put on it on to Zwift.
type IntervalsConnection struct {
	UserID pgtype.UUID
	// intervals.icu's ID of the athlete, like "i12345".
	AthleteID string
	// The athlete's API key.
	APIKey      string
	AthleteName string
	// Whether the athlete connected Zwift on intervals.icu, and lets it
	// put workouts on Zwift, as of the last sync.
	ZwiftConnected      bool
	ZwiftUploadWorkouts bool
	// When rides were last put on intervals.icu, zero if never.
	SyncTime time.Time
	// What the last sync did, or why it failed.
	SyncMessage string
}

func intervalsConnectionFromDB(row *gen.IntervalsConnection) *IntervalsConnection {
	c := &IntervalsConnection{
		UserID:              row.UserID,
		AthleteID:           row.AthleteID,
		APIKey:              row.APIKey,
		AthleteName:         row.AthleteName,
		ZwiftConnected:      row.ZwiftConnected,
		ZwiftUploadWorkouts: row.ZwiftUploadWorkouts,
		SyncMessage:         row.SyncMessage,
	}
	if row.SyncTime.Valid {
		c.SyncTime = row.SyncTime.Time
	}
	return c
}

// SetIntervalsConnection creates or replaces the user's intervals.icu
// connection, clearing the message of the last sync.
func (r *Repository) SetIntervalsConnection(ctx context.Context, c *IntervalsConnection) (*IntervalsConnection, error) {
	row, err := r.q.UpsertIntervalsConnection(ctx, &gen.UpsertIntervalsConnectionParams{
		UserID:              c.UserID,
		AthleteID:           c.AthleteID,
		APIKey:              c.APIKey,
		AthleteName:         c.AthleteName,
		ZwiftConnected:      c.ZwiftConnected,
		ZwiftUploadWorkouts: c.ZwiftUploadWorkouts,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to store intervals.icu connection: %w", err)
	}
	return intervalsConnectionFromDB(row), nil
}

// GetIntervalsConnection gets the user's intervals.icu connection. It
// returns store.ErrNotFound if they have none.
func (r *Repository) GetIntervalsConnection(ctx context.Context, userID pgtype.UUID) (*IntervalsConnection, error) {
	row, err := r.q.GetIntervalsConnection(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get intervals.icu connection: %w", err)
	}
	return intervalsConnectionFromDB(row), nil
}

// ListIntervalsConnections lists every user's intervals.icu connection,
// for the scheduled sync.
func (r *Repository) ListIntervalsConnections(ctx context.Context) ([]*IntervalsConnection, error) {
	rows, err := r.q.ListIntervalsConnections(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list intervals.icu connections: %w", err)
	}
	result := make([]*IntervalsConnection, len(rows))
	for i, row := range rows {
		result[i] = intervalsConnectionFromDB(row)
	}
	return result, nil
}

// UpdateIntervalsAthlete records what intervals.icu said about the athlete
// in a sync: their name, and whether it puts workouts on Zwift.
func (r *Repository) UpdateIntervalsAthlete(ctx context.Context, c *IntervalsConnection) error {
	if err := r.q.UpdateIntervalsAthlete(ctx, &gen.UpdateIntervalsAthleteParams{
		UserID:              c.UserID,
		AthleteName:         c.AthleteName,
		ZwiftConnected:      c.ZwiftConnected,
		ZwiftUploadWorkouts: c.ZwiftUploadWorkouts,
	}); err != nil {
		return fmt.Errorf("failed to update intervals.icu athlete: %w", err)
	}
	return nil
}

// FinishIntervalsSync records when the user's rides were put on
// intervals.icu, and what the sync did or why it failed.
func (r *Repository) FinishIntervalsSync(ctx context.Context, userID pgtype.UUID, at time.Time, message string) error {
	if err := r.q.FinishIntervalsSync(ctx, &gen.FinishIntervalsSyncParams{
		UserID:      userID,
		SyncTime:    pgtype.Timestamptz{Time: at, Valid: !at.IsZero()},
		SyncMessage: message,
	}); err != nil {
		return fmt.Errorf("failed to record intervals.icu sync: %w", err)
	}
	return nil
}

// DeleteIntervalsConnection deletes the user's intervals.icu connection
// and the record of the rides put on it. It returns store.ErrNotFound if
// they have none.
func (r *Repository) DeleteIntervalsConnection(ctx context.Context, userID pgtype.UUID) error {
	if err := r.q.DeleteIntervalsEvents(ctx, userID); err != nil {
		return fmt.Errorf("failed to remove intervals.icu events: %w", err)
	}
	n, err := r.q.DeleteIntervalsConnection(ctx, userID)
	if err != nil {
		return fmt.Errorf("failed to delete intervals.icu connection: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// IntervalsEvent is a ride on the user's intervals.icu calendar.
type IntervalsEvent struct {
	ID pgtype.UUID
	// Invalid once the workout was deleted, so it's removed from
	// intervals.icu too.
	WorkoutID pgtype.UUID
	// The workout's date, zero if it was deleted.
	WorkoutDate time.Time
	// intervals.icu's ID of the event.
	EventID int64
	// A hash of what was sent, to send it again only when it changes.
	ContentHash string
}

// ListIntervalsEvents lists the rides on the user's intervals.icu
// calendar.
func (r *Repository) ListIntervalsEvents(ctx context.Context, userID pgtype.UUID) ([]*IntervalsEvent, error) {
	rows, err := r.q.ListIntervalsEvents(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list intervals.icu events: %w", err)
	}
	result := make([]*IntervalsEvent, len(rows))
	for i, row := range rows {
		result[i] = &IntervalsEvent{
			ID:          row.ID,
			WorkoutID:   row.WorkoutID,
			WorkoutDate: store.DateFromPG(row.WorkoutDate),
			EventID:     row.EventID,
			ContentHash: row.ContentHash,
		}
	}
	return result, nil
}

// SetIntervalsEvent records a ride put on the user's intervals.icu
// calendar, replacing the record of its earlier version.
func (r *Repository) SetIntervalsEvent(ctx context.Context, userID pgtype.UUID, e *IntervalsEvent) error {
	if err := r.q.UpsertIntervalsEvent(ctx, &gen.UpsertIntervalsEventParams{
		UserID:      userID,
		WorkoutID:   e.WorkoutID,
		EventID:     e.EventID,
		ContentHash: e.ContentHash,
	}); err != nil {
		return fmt.Errorf("failed to record intervals.icu event: %w", err)
	}
	return nil
}

// RemoveIntervalsEvent forgets a ride removed from the user's
// intervals.icu calendar.
func (r *Repository) RemoveIntervalsEvent(ctx context.Context, userID, id pgtype.UUID) error {
	if err := r.q.DeleteIntervalsEvent(ctx, &gen.DeleteIntervalsEventParams{ID: id, UserID: userID}); err != nil {
		return fmt.Errorf("failed to remove intervals.icu event: %w", err)
	}
	return nil
}
