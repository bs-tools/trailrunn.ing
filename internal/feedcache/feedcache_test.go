package feedcache

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/bs-tools/trailrunn.ing/internal/blob"
	"github.com/bs-tools/trailrunn.ing/internal/errreport"
	"github.com/jackc/pgx/v5/pgtype"
)

// fakeUsers has one user's feed.
type fakeUsers struct {
	token, timezone string
}

func (u *fakeUsers) GetUserCalendarFeed(context.Context, pgtype.UUID) (string, string, error) {
	return u.token, u.timezone, nil
}

func TestCache(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, err := blob.NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	users := &fakeUsers{token: "secret", timezone: "America/Vancouver"}
	c := New(dir, users, errreport.NewLocal(slog.New(slog.NewTextHandler(io.Discard, nil))))
	var userID pgtype.UUID

	// Nothing is cached at first.
	entry, err := c.Get(ctx, "secret", FormatCalendar)
	if err != nil || entry.Body != nil || entry.Generation != 0 {
		t.Fatalf("Get: got %+v, %v, want nothing", entry, err)
	}

	// A feed is cached with its date and time zone, under a hash of the
	// token, never the token itself.
	entry.Body, entry.Date, entry.TimeZone = []byte("BEGIN:VCALENDAR\r\n"), "2026-12-15", "America/Vancouver"
	if err := c.Put(ctx, "secret", FormatCalendar, entry); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := c.Get(ctx, "secret", FormatCalendar)
	if err != nil || string(got.Body) != "BEGIN:VCALENDAR\r\n" || got.Date != "2026-12-15" || got.TimeZone != "America/Vancouver" || got.Generation == 0 {
		t.Fatalf("Get: got %+v, %v, want the cached feed", got, err)
	}
	if _, err := dir.Get(ctx, Prefix+"secret/"+FormatCalendar); err == nil {
		t.Error("the feed is stored under its token")
	}
	if other, err := c.Get(ctx, "secret", FormatHomeAssistant); err != nil || other.Body != nil {
		t.Errorf("Get of another format: got %+v, %v, want nothing", other, err)
	}

	// The time zone being unchanged keeps the feed.
	c.CheckZone(ctx, userID)
	if got, _ := c.Get(ctx, "secret", FormatCalendar); got.Body == nil {
		t.Error("CheckZone invalidated a feed in the user's time zone")
	}

	// A feed rendered before an invalidation isn't stored after it: its
	// generation is the one before.
	stale := got
	c.Invalidate(ctx, userID)
	invalidated, err := c.Get(ctx, "secret", FormatCalendar)
	if err != nil || invalidated.Body != nil || invalidated.Generation == 0 {
		t.Fatalf("Get after Invalidate: got %+v, %v, want an invalidated feed", invalidated, err)
	}
	stale.Body = []byte("stale")
	if err := c.Put(ctx, "secret", FormatCalendar, stale); err != nil {
		t.Fatalf("Put of a stale feed: %v", err)
	}
	if got, _ := c.Get(ctx, "secret", FormatCalendar); got.Body != nil {
		t.Errorf("a stale feed was stored: %q", got.Body)
	}

	// A feed rendered since is.
	invalidated.Body, invalidated.Date, invalidated.TimeZone = []byte("fresh"), "2026-12-15", "America/Vancouver"
	if err := c.Put(ctx, "secret", FormatCalendar, invalidated); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if got, _ := c.Get(ctx, "secret", FormatCalendar); string(got.Body) != "fresh" {
		t.Errorf("Get: got %q, want the fresh feed", got.Body)
	}

	// A change of the user's time zone invalidates feeds in the old one.
	users.timezone = "Asia/Tokyo"
	c.CheckZone(ctx, userID)
	if got, _ := c.Get(ctx, "secret", FormatCalendar); got.Body != nil {
		t.Errorf("CheckZone kept a feed in another time zone: %q", got.Body)
	}

	// A nil cache caches nothing.
	var none *Cache
	none.Invalidate(ctx, userID)
	none.CheckZone(ctx, userID)
	if err := none.Clear(ctx, "secret"); err != nil {
		t.Errorf("Clear of a nil cache: %v", err)
	}
}
