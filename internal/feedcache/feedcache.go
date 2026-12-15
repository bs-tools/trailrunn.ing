// Package feedcache caches users' rendered calendar feeds in Cloud Storage,
// so the apps that poll them, like Home Assistant every 15 minutes, don't
// wake the database, which Neon only suspends after 5 idle minutes. Reading
// and writing Cloud Storage doesn't touch it, and its free tier's 50,000
// reads and 5,000 writes a month cover the polling.
//
// A feed is cached under a hash of its token, never the token itself, with
// the date it was rendered on in its user's time zone: its window and which
// workouts are done depend on the day, so a feed is rendered again on a new
// day. Whatever changes what a feed shows invalidates it: a write of the
// user's workouts, logs, activities or time zone calls Invalidate or
// CheckZone after committing. Replacing or deleting a token calls Clear, so
// its feed stops working at once.
//
// Invalidating overwrites the cached feeds with an empty object rather than
// deleting them, and a rendered feed is only stored if the object's
// generation is still the one read before rendering it. So a feed rendered
// from the database before a change committed is never stored after the
// change invalidated it.
package feedcache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/bs-tools/trailrunn.ing/internal/blob"
	"github.com/bs-tools/trailrunn.ing/internal/errreport"
	"github.com/jackc/pgx/v5/pgtype"
)

// The formats of feeds, each cached separately.
const (
	// FormatCalendar is the feed for calendar apps.
	FormatCalendar = "calendar"
	// FormatHomeAssistant is the feed for home automation.
	FormatHomeAssistant = "home-assistant"
)

// formats are all the formats, whose feeds invalidating replaces.
var formats = []string{FormatCalendar, FormatHomeAssistant}

// Prefix is the prefix of the cached feeds' keys, which the bucket's
// lifecycle rule deletes after a few days, so feeds that stopped being
// polled, and invalidated ones, don't stay.
const Prefix = "calendar-feeds/"

// header starts a cached feed, followed by the date it was rendered on, the
// time zone it was rendered in and a newline.
const header = "trailrunn.ing feed v1 "

// Users finds a user's feed.
type Users interface {
	// GetUserCalendarFeed returns the token of the user's calendar feed,
	// empty if they have none, and the time zone of its local times.
	GetUserCalendarFeed(ctx context.Context, userID pgtype.UUID) (token, timezone string, err error)
}

// Cache caches rendered feeds. A nil Cache caches nothing, so callers don't
// check whether caching is set up.
type Cache struct {
	store  blob.Versioned
	users  Users
	report *errreport.Reporter
}

// New creates a cache of feeds in store, finding users' feeds with users.
func New(store blob.Versioned, users Users, report *errreport.Reporter) *Cache {
	return &Cache{store: store, users: users, report: report}
}

// Entry is a cached feed.
type Entry struct {
	// Body is the rendered feed, nil if none is cached.
	Body []byte
	// Date is the date it was rendered on, YYYY-MM-DD in TimeZone.
	Date string
	// TimeZone is the time zone it was rendered in, empty for UTC.
	TimeZone string
	// Generation is the cached object's, 0 if there's none, for Put.
	Generation int64
}

// key returns the key of a feed. The token is hashed, so the bucket doesn't
// hold secrets, and its hash is unguessable as the token is.
func key(token, format string) string {
	sum := sha256.Sum256([]byte(token))
	return Prefix + hex.EncodeToString(sum[:]) + "/" + format
}

// Get returns the cached feed of the token in a format: an entry without a
// body if none is cached, or the cached one was invalidated.
func (c *Cache) Get(ctx context.Context, token, format string) (Entry, error) {
	data, generation, err := c.store.GetGeneration(ctx, key(token, format))
	if errors.Is(err, blob.ErrNotFound) {
		return Entry{}, nil
	}
	if err != nil {
		return Entry{}, fmt.Errorf("failed to get cached feed: %w", err)
	}
	entry := Entry{Generation: generation}
	// An invalidated feed is empty.
	rest, ok := bytes.CutPrefix(data, []byte(header))
	if !ok {
		return entry, nil
	}
	line, body, ok := bytes.Cut(rest, []byte("\n"))
	if !ok {
		return entry, nil
	}
	date, timezone, _ := strings.Cut(string(line), " ")
	entry.Body, entry.Date, entry.TimeZone = body, date, timezone
	return entry, nil
}

// Put caches a rendered feed of the token in a format, with the date and
// time zone it was rendered in, unless the cached feed changed since Get
// returned the entry's generation: then the feed was invalidated meanwhile,
// and might be out of date, so it isn't stored.
func (c *Cache) Put(ctx context.Context, token, format string, entry Entry) error {
	data := make([]byte, 0, len(header)+len(entry.Date)+len(entry.TimeZone)+2+len(entry.Body))
	data = fmt.Appendf(data, "%s%s %s\n", header, entry.Date, entry.TimeZone)
	data = append(data, entry.Body...)
	err := c.store.PutIfGeneration(ctx, key(token, format), data, "text/calendar; charset=utf-8", entry.Generation)
	if errors.Is(err, blob.ErrConflict) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to cache feed: %w", err)
	}
	return nil
}

// Clear invalidates the token's cached feeds, as when it's replaced or
// deleted. It returns an error rather than reporting it, as a feed that
// stays cached keeps a token working that mustn't.
func (c *Cache) Clear(ctx context.Context, token string) error {
	if c == nil || token == "" {
		return nil
	}
	for _, format := range formats {
		if err := c.store.Put(ctx, key(token, format), nil, "text/calendar; charset=utf-8"); err != nil {
			return fmt.Errorf("failed to invalidate cached feed: %w", err)
		}
	}
	return nil
}

// Invalidate invalidates the user's cached feeds, after a change to what
// they show, like their workouts. It reports failures, as the change is
// done: the feeds stay out of date until the next day or change.
func (c *Cache) Invalidate(ctx context.Context, userID pgtype.UUID) {
	if c == nil {
		return
	}
	token, _, err := c.users.GetUserCalendarFeed(ctx, userID)
	if err == nil {
		err = c.Clear(ctx, token)
	}
	if err != nil {
		c.report.Report(ctx, "Failed to invalidate cached calendar feeds", err)
	}
}

// CheckZone invalidates the user's cached feeds if they were rendered in
// another time zone than the user's now, after a change to their
// activities, whose zones are the feeds' until the user sets one. It
// reports failures.
func (c *Cache) CheckZone(ctx context.Context, userID pgtype.UUID) {
	if c == nil {
		return
	}
	if err := c.checkZone(ctx, userID); err != nil {
		c.report.Report(ctx, "Failed to invalidate cached calendar feeds", err)
	}
}

func (c *Cache) checkZone(ctx context.Context, userID pgtype.UUID) error {
	token, timezone, err := c.users.GetUserCalendarFeed(ctx, userID)
	if err != nil || token == "" {
		return err
	}
	for _, format := range formats {
		entry, err := c.Get(ctx, token, format)
		if err != nil {
			return err
		}
		if entry.Body != nil && entry.TimeZone != timezone {
			return c.Clear(ctx, token)
		}
	}
	return nil
}
