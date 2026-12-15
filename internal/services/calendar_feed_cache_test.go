package services_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/feedcache"
	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	usersv1 "github.com/bs-tools/trailrunn.ing/internal/gen/users/v1"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// TestCalendarFeedCache checks that feeds are served from the cache, without
// the database, until a change to what they show, or a new day. The tests
// change workouts in the database directly, which nothing invalidates, to
// see whether a feed came from the cache or the database.
func TestCalendarFeedCache(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()

	today := time.Now().UTC().Truncate(24 * time.Hour)
	tomorrow := today.AddDate(0, 0, 1).Format(time.DateOnly)
	plan, err := e.plans.CreateTrainingPlan(ctx, plansv1.CreateTrainingPlanRequest_builder{
		Plan: plansv1.TrainingPlan_builder{
			Name: "Build", StartDate: today.AddDate(0, 0, -1).Format(time.DateOnly), EndDate: today.AddDate(0, 0, 60).Format(time.DateOnly),
		}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	run := plansv1.RunWorkout_builder{Intensity: plansv1.RunIntensity_RUN_INTENSITY_BASE, TargetDurationSeconds: 3600}.Build()
	created, err := e.plans.CreateWorkouts(ctx, plansv1.CreateWorkoutsRequest_builder{
		PlanId: plan.GetPlan().GetId(),
		Workouts: []*plansv1.Workout{
			plansv1.Workout_builder{Date: tomorrow, Title: "Hills", StartTime: "17:00", Run: run}.Build(),
			plansv1.Workout_builder{Date: tomorrow, Title: "Flats", StartTime: "07:00", Run: run}.Build(),
		},
	}.Build())
	if err != nil {
		t.Fatalf("CreateWorkouts: %v", err)
	}
	hills := created.GetWorkouts()[0].GetId()
	feed, err := e.shares.CreateCalendarFeed(ctx, &plansv1.CreateCalendarFeedRequest{})
	if err != nil {
		t.Fatalf("CreateCalendarFeed: %v", err)
	}
	url := feed.GetFeed().GetUrl() + "?format=home-assistant"
	token := strings.TrimSuffix(strings.TrimPrefix(feed.GetFeed().GetUrl(), "https://trail.example/calendar/"), ".ics")

	// rename renames the hill workout behind the cache's back.
	rename := func(title string) {
		t.Helper()
		if _, err := e.db.Exec(ctx, "update workouts set title = $1 where id = $2", title, hills); err != nil {
			t.Fatal(err)
		}
	}
	// fetch gets the feed, checking it has want.
	fetch := func(step, want string) {
		t.Helper()
		resp, body := e.get(url, "")
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s: got %d, Cache-Control %q", step, resp.StatusCode, resp.Header.Get("Cache-Control"))
		}
		if !strings.Contains(string(body), want) {
			t.Errorf("%s: the feed doesn't have %q:\n%s", step, want, body)
		}
	}

	// The second fetch of the day comes from the cache.
	fetch("first fetch", "SUMMARY:Base run: Hills\r\n")
	rename("Renamed in the database")
	fetch("second fetch", "SUMMARY:Base run: Hills\r\n")

	// Updating a workout invalidates the cache.
	if _, err := e.plans.UpdateWorkout(ctx, plansv1.UpdateWorkoutRequest_builder{
		Workout:    plansv1.Workout_builder{Id: hills, Title: "Hill repeats"}.Build(),
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
	}.Build()); err != nil {
		t.Fatalf("UpdateWorkout: %v", err)
	}
	fetch("after UpdateWorkout", "SUMMARY:Base run: Hill repeats\r\n")
	rename("Hills again")
	fetch("cached after UpdateWorkout", "SUMMARY:Base run: Hill repeats\r\n")

	// So does deleting one.
	if _, err := e.plans.DeleteWorkouts(ctx, plansv1.DeleteWorkoutsRequest_builder{
		PlanId: plan.GetPlan().GetId(), Ids: []string{created.GetWorkouts()[1].GetId()},
	}.Build()); err != nil {
		t.Fatalf("DeleteWorkouts: %v", err)
	}
	fetch("after DeleteWorkouts", "SUMMARY:Base run: Hills again\r\n")

	// And setting the time zone.
	rename("Hills in Zurich")
	if _, err := e.users.SetTimeZone(ctx, usersv1.SetTimeZoneRequest_builder{TimeZone: "Europe/Zurich"}.Build()); err != nil {
		t.Fatalf("SetTimeZone: %v", err)
	}
	fetch("after SetTimeZone", "SUMMARY:Base run: Hills in Zurich\r\n")

	// A feed cached on another day is rendered again.
	rename("Hills tomorrow")
	entry, err := e.feeds.Get(ctx, token, feedcache.FormatHomeAssistant)
	if err != nil || entry.Body == nil {
		t.Fatalf("Get: got %v, %v, want the cached feed", entry, err)
	}
	entry.Date = today.AddDate(0, 0, -2).Format(time.DateOnly)
	if err := e.feeds.Put(ctx, token, feedcache.FormatHomeAssistant, entry); err != nil {
		t.Fatalf("Put: %v", err)
	}
	fetch("on a new day", "SUMMARY:Base run: Hills tomorrow\r\n")

	// Replacing the token stops the old one working at once, though its
	// feed was cached, and Basic auth with it is refused.
	fetch("cached before replacing the token", "SUMMARY:Base run: Hills tomorrow\r\n")
	basic := func(password string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, e.srv.URL+"/calendar/workouts.ics?format=home-assistant", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.SetBasicAuth("feed", password)
		resp, err := e.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := basic(token); code != http.StatusOK {
		t.Fatalf("Basic auth before replacing the token: %d", code)
	}
	replaced, err := e.shares.CreateCalendarFeed(ctx, &plansv1.CreateCalendarFeedRequest{})
	if err != nil {
		t.Fatalf("CreateCalendarFeed: %v", err)
	}
	if resp, _ := e.get(url, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("the replaced token: %d, want 404", resp.StatusCode)
	}
	if code := basic(token); code != http.StatusUnauthorized {
		t.Errorf("Basic auth with the replaced token: %d, want 401", code)
	}

	// Deleting the feed stops the new token working, cached or not.
	url = replaced.GetFeed().GetUrl() + "?format=home-assistant"
	token = strings.TrimSuffix(strings.TrimPrefix(replaced.GetFeed().GetUrl(), "https://trail.example/calendar/"), ".ics")
	fetch("the new token", "SUMMARY:Base run: Hills tomorrow\r\n")
	if code := basic(token); code != http.StatusOK {
		t.Fatalf("Basic auth with the new token: %d", code)
	}
	if _, err := e.shares.DeleteCalendarFeed(ctx, &plansv1.DeleteCalendarFeedRequest{}); err != nil {
		t.Fatalf("DeleteCalendarFeed: %v", err)
	}
	if resp, _ := e.get(url, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("the deleted token: %d, want 404", resp.StatusCode)
	}
	if code := basic(token); code != http.StatusUnauthorized {
		t.Errorf("Basic auth with the deleted token: %d, want 401", code)
	}
}
