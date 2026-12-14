package services_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	intervalsv1 "github.com/bs-tools/trailrunn.ing/internal/gen/intervals/v1"
	"github.com/bs-tools/trailrunn.ing/internal/gen/intervals/v1/intervalsv1connect"
	plansv1 "github.com/bs-tools/trailrunn.ing/internal/gen/plans/v1"
	"github.com/bs-tools/trailrunn.ing/internal/intervals"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// intervalsKey is the API key fakeIntervals accepts.
const intervalsKey = "good-intervals-key"

// fakeIntervals is intervals.icu's API: an athlete's calendar of events,
// matched by their uid as intervals.icu does with upsertOnUid.
type fakeIntervals struct {
	srv *httptest.Server
	mu  sync.Mutex
	// The events by uid.
	events  map[string]*intervals.Event
	nextID  int64
	upserts int
	// What the athlete's settings say about Zwift.
	zwiftUserID         string
	zwiftUploadWorkouts bool
}

func newFakeIntervals(t *testing.T) *fakeIntervals {
	f := &fakeIntervals{events: map[string]*intervals.Event{}, nextID: 100}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/athlete/0", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "i42", "name": "Ride Rider", "zwift_user_id": f.zwiftUserID, "zwift_upload_workouts": f.zwiftUploadWorkouts,
		})
	})
	mux.HandleFunc("POST /api/v1/athlete/0/events/bulk", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("upsertOnUid") != "true" {
			http.Error(w, "upsertOnUid is required", http.StatusBadRequest)
			return
		}
		var events []*intervals.Event
		if err := json.NewDecoder(r.Body).Decode(&events); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.upserts++
		for _, e := range events {
			if existing, ok := f.events[e.UID]; ok {
				e.ID = existing.ID
			} else {
				f.nextID++
				e.ID = f.nextID
			}
			f.events[e.UID] = e
		}
		_ = json.NewEncoder(w).Encode(events)
	})
	mux.HandleFunc("PUT /api/v1/athlete/0/events/bulk-delete", func(w http.ResponseWriter, r *http.Request) {
		var doomed []struct{ ID int64 }
		if err := json.NewDecoder(r.Body).Decode(&doomed); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		deleted := 0
		for _, d := range doomed {
			for uid, e := range f.events {
				if e.ID == d.ID {
					delete(f.events, uid)
					deleted++
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]int{"eventsDeleted": deleted})
	})
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, key, ok := r.BasicAuth(); !ok || user != "API_KEY" || key != intervalsKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// snapshot returns the events on the calendar, by name, and how many
// upserts there were.
func (f *fakeIntervals) snapshot() (map[string]*intervals.Event, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	byName := map[string]*intervals.Event{}
	for _, e := range f.events {
		byName[e.Name] = e
	}
	return byName, f.upserts
}

func TestIntervals(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()

	got, err := e.intervalsAPI.GetIntervalsConnection(ctx, intervalsv1.GetIntervalsConnectionRequest_builder{}.Build())
	if err != nil {
		t.Fatalf("GetIntervalsConnection: %v", err)
	}
	if got.GetConnection().GetConnected() {
		t.Error("got connected before connecting")
	}

	today := time.Now().UTC()
	day := func(offset int) string { return today.AddDate(0, 0, offset).Format(time.DateOnly) }
	plan, err := e.plans.CreateTrainingPlan(ctx, plansv1.CreateTrainingPlanRequest_builder{
		Plan: plansv1.TrainingPlan_builder{Name: "Winter", StartDate: day(-7), EndDate: day(60)}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	ride := func(date, title string) *plansv1.Workout {
		return plansv1.Workout_builder{Date: date, Title: title, CrossTraining: plansv1.CrossTrainingWorkout_builder{
			Sport: plansv1.CrossTrainingSport_CROSS_TRAINING_SPORT_INDOOR_CYCLING, TargetDurationSeconds: 45 * 60,
		}.Build()}.Build()
	}
	created, err := e.plans.CreateWorkouts(ctx, plansv1.CreateWorkoutsRequest_builder{
		PlanId: plan.GetPlan().GetId(),
		Workouts: []*plansv1.Workout{
			ride(day(2), "Easy spin"),
			ride(day(30), "Later spin"),
			plansv1.Workout_builder{Date: day(3), Title: "Trail run", Run: plansv1.RunWorkout_builder{
				Intensity:            plansv1.RunIntensity_RUN_INTENSITY_BASE,
				TargetDistanceMeters: 8000,
			}.Build()}.Build(),
		},
	}.Build())
	if err != nil {
		t.Fatalf("CreateWorkouts: %v", err)
	}
	easy, later := created.GetWorkouts()[0], created.GetWorkouts()[1]

	// Connections are credentials, so API tokens can't set them.
	if _, err := e.intervalsAPI.ConnectIntervals(ctx, intervalsv1.ConnectIntervalsRequest_builder{ApiKey: intervalsKey}.Build()); err == nil {
		t.Error("connected with an API token, want only the session to")
	}
	_, err = e.intervalsSession.ConnectIntervals(ctx, intervalsv1.ConnectIntervalsRequest_builder{ApiKey: "wrong"}.Build())
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("got %v connecting with a wrong key, want INVALID_ARGUMENT", err)
	}

	connected, err := e.intervalsSession.ConnectIntervals(ctx, intervalsv1.ConnectIntervalsRequest_builder{ApiKey: " " + intervalsKey + "\n"}.Build())
	if err != nil {
		t.Fatalf("ConnectIntervals: %v", err)
	}
	conn := connected.GetConnection()
	if !conn.GetConnected() || conn.GetAthleteName() != "Ride Rider" || conn.GetAthleteId() != "i42" || conn.GetZwiftConnected() {
		t.Errorf("got connection %v, want Ride Rider's, without Zwift", conn)
	}
	if msg := conn.GetSyncMessage(); !strings.Contains(msg, "Put 1 rides") || !strings.Contains(msg, "Connect Zwift") {
		t.Errorf("got message %q, want 1 ride put there and a hint to connect Zwift", msg)
	}
	events, upserts := e.intervals.snapshot()
	spin := events["Easy spin"]
	switch {
	case len(events) != 1 || spin == nil:
		t.Fatalf("got events %v, want only the ride of the coming days", events)
	case spin.Type != "VirtualRide" || spin.Category != "WORKOUT" || !spin.Indoor:
		t.Errorf("got event %+v, want an indoor VirtualRide workout", spin)
	case spin.StartDateLocal != day(2)+"T00:00:00" || spin.MovingTimeSeconds != 45*60:
		t.Errorf("got start %q and %d s, want %s and 2700 s", spin.StartDateLocal, spin.MovingTimeSeconds, day(2))
	case spin.UID != "trailrunn.ing-"+easy.GetId() || spin.Filename != "Easy spin.zwo":
		t.Errorf("got uid %q and file %q", spin.UID, spin.Filename)
	case !strings.Contains(spin.FileContents, `<SteadyState Duration="1800" Power="0.65" Cadence="85">`):
		t.Errorf("got file %s, want the default zone 2 ride", spin.FileContents)
	}

	// An unchanged ride isn't sent again, and the sync sees Zwift
	// connected.
	e.intervals.mu.Lock()
	e.intervals.zwiftUserID, e.intervals.zwiftUploadWorkouts = "123", true
	e.intervals.mu.Unlock()
	synced, err := e.intervalsAPI.SyncIntervals(ctx, intervalsv1.SyncIntervalsRequest_builder{}.Build())
	if err != nil {
		t.Fatalf("SyncIntervals: %v", err)
	}
	if conn := synced.GetConnection(); conn.GetSyncMessage() != "intervals.icu is up to date." || !conn.GetZwiftConnected() || !conn.GetZwiftUploadWorkouts() {
		t.Errorf("got connection %v, want it up to date, with Zwift", conn)
	}
	if _, n := e.intervals.snapshot(); n != upserts {
		t.Errorf("got %d upserts after syncing an unchanged ride, want %d", n, upserts)
	}

	// Changed and moved rides go there right away, updated in place.
	if _, err := e.plans.UpdateWorkout(ctx, plansv1.UpdateWorkoutRequest_builder{
		Workout:    plansv1.Workout_builder{Id: easy.GetId(), Title: "Easy endurance"}.Build(),
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
	}.Build()); err != nil {
		t.Fatalf("UpdateWorkout: %v", err)
	}
	if _, err := e.plans.UpdateWorkout(ctx, plansv1.UpdateWorkoutRequest_builder{
		Workout:    plansv1.Workout_builder{Id: later.GetId(), Date: day(4)}.Build(),
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"date"}},
	}.Build()); err != nil {
		t.Fatalf("UpdateWorkout: %v", err)
	}
	events, _ = e.intervals.snapshot()
	if len(events) != 2 || events["Easy endurance"] == nil || events["Easy endurance"].ID != spin.ID || events["Later spin"] == nil {
		t.Errorf("got events %v, want the renamed ride updated in place and the moved one added", events)
	}

	// Deleted rides are removed.
	if _, err := e.plans.DeleteWorkouts(ctx, plansv1.DeleteWorkoutsRequest_builder{
		PlanId: plan.GetPlan().GetId(), Ids: []string{easy.GetId()},
	}.Build()); err != nil {
		t.Fatalf("DeleteWorkouts: %v", err)
	}
	if events, _ = e.intervals.snapshot(); len(events) != 1 || events["Later spin"] == nil {
		t.Errorf("got events %v after deleting a ride, want only the other", events)
	}

	// Another user has no connection.
	otherClient := connect.NewClient(connecthttp.NewTransport(e.srv.Client(), e.srv.URL), bearerInterceptor(e.otherToken))
	other, err := intervalsv1connect.NewIntervalsServiceClient(otherClient).GetIntervalsConnection(ctx, intervalsv1.GetIntervalsConnectionRequest_builder{}.Build())
	if err != nil || other.GetConnection().GetConnected() {
		t.Errorf("got %v, %v for another user, want no connection", other, err)
	}

	// Disconnecting removes the upcoming rides.
	if _, err := e.intervalsSession.DisconnectIntervals(ctx, intervalsv1.DisconnectIntervalsRequest_builder{}.Build()); err != nil {
		t.Fatalf("DisconnectIntervals: %v", err)
	}
	if events, _ = e.intervals.snapshot(); len(events) != 0 {
		t.Errorf("got events %v after disconnecting, want none", events)
	}
	got, err = e.intervalsAPI.GetIntervalsConnection(ctx, intervalsv1.GetIntervalsConnectionRequest_builder{}.Build())
	if err != nil || got.GetConnection().GetConnected() {
		t.Errorf("got %v, %v after disconnecting, want no connection", got, err)
	}
	if _, err := e.intervalsAPI.SyncIntervals(ctx, intervalsv1.SyncIntervalsRequest_builder{}.Build()); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("got %v syncing without a connection, want FAILED_PRECONDITION", err)
	}
}
