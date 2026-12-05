package garmin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/activities"
	"github.com/bs-tools/trailrunn.ing/internal/garmin"
	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/plans"
	"github.com/bs-tools/trailrunn.ing/internal/routes"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
)

// RouteRepository reads the routes of workouts.
type RouteRepository interface {
	GetRoute(ctx context.Context, userID, routeID pgtype.UUID) (*routes.Route, error)
}

// courseLeadDays is how many days before a run its route is put on Garmin
// as a course, and kept up to date there: on the day of the run and the two
// before. Courses Garmin already synced to a watch stay there whatever the
// app does, so routes still being planned would leave a version on the
// watch for every change. The final route is sent shortly before the run
// instead, which also leaves time for the watch to sync it.
const courseLeadDays = 2

// syncCourses puts the routes of the user's runs and races of the coming
// courseLeadDays on their Garmin account as courses, which Garmin syncs to
// the watch to navigate, updating those whose route changed and removing
// those no longer coming up. The courses of runs further away that are
// already on Garmin are kept as they are until then. The courses the user
// sent themselves are kept, and updated when their route changes. Routes
// that didn't change aren't sent again. It returns what it did, and the
// names of the courses on Garmin by route.
func (s *Syncer) syncCourses(ctx context.Context, conn *activities.GarminConnection, token string, today time.Time, workouts []*plans.Workout) (string, map[pgtype.UUID]string, error) {
	onGarmin, err := s.plans.ListGarminCourses(ctx, conn.UserID)
	if err != nil {
		return "", nil, err
	}
	byRoute := map[pgtype.UUID]*plans.GarminCourse{}
	var orphaned []*plans.GarminCourse
	for _, c := range onGarmin {
		if !c.RouteID.Valid {
			// The courses of deleted routes, which are all removed.
			orphaned = append(orphaned, c)
			continue
		}
		byRoute[c.RouteID] = c
	}
	// The routes coming up, in date order, then those the user sent.
	firstRun := upcomingRouteDates(workouts)
	wanted := upcomingRoutes(workouts)
	seen := map[pgtype.UUID]bool{}
	for _, id := range wanted {
		seen[id] = true
	}
	for _, c := range onGarmin {
		if c.Sent && c.RouteID.Valid && !seen[c.RouteID] {
			seen[c.RouteID] = true
			wanted = append(wanted, c.RouteID)
		}
	}
	lead := today.AddDate(0, 0, courseLeadDays)
	var counts courseCounts
	var skipped []string
	names := map[pgtype.UUID]string{}
	for _, routeID := range wanted {
		existing := byRoute[routeID]
		sent := existing != nil && existing.Sent
		if date, ok := firstRun[routeID]; ok && !sent && date.After(lead) {
			// The run is too far off to send its route yet. A course
			// already on Garmin is kept as it is until then.
			if existing != nil {
				route, err := s.routes.GetRoute(ctx, conn.UserID, routeID)
				if err != nil && !errors.Is(err, store.ErrNotFound) {
					return "", nil, err
				}
				if route != nil {
					names[routeID] = courseName(route)
				}
			}
			continue
		}
		route, err := s.routes.GetRoute(ctx, conn.UserID, routeID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return "", nil, err
		}
		change, err := s.putCourse(ctx, conn.UserID, token, route, existing, sent)
		if errors.Is(err, errCourseTooLong) {
			skipped = append(skipped, route.Name)
			continue
		}
		if err != nil {
			return "", nil, err
		}
		names[routeID] = courseName(route)
		counts.add(change)
	}
	// Courses of routes no longer coming up or sent, or deleted, are
	// removed, so Garmin Connect only holds the courses about to be run.
	for routeID, c := range byRoute {
		if !seen[routeID] {
			orphaned = append(orphaned, c)
		}
	}
	for _, c := range orphaned {
		if err := s.removeCourse(ctx, conn.UserID, token, c); err != nil {
			return "", nil, err
		}
		counts.removed++
	}
	message := counts.message()
	if len(skipped) > 0 {
		message = strings.TrimSpace(message + fmt.Sprintf(" Routes too long for a Garmin course: %s.", strings.Join(skipped, ", ")))
	}
	return message, names, nil
}

// courseCounts counts what a sync did to the courses on Garmin.
type courseCounts struct {
	added, updated, removed int
}

func (c *courseCounts) add(change courseChange) {
	switch change {
	case courseAdded:
		c.added++
	case courseUpdated:
		c.updated++
	case courseReplaced:
		c.added++
		c.removed++
	case courseUnchanged:
	}
}

func (c courseCounts) message() string {
	var parts []string
	if c.added > 0 {
		parts = append(parts, fmt.Sprintf("put %d courses on Garmin", c.added))
	}
	if c.updated > 0 {
		parts = append(parts, fmt.Sprintf("updated %d", c.updated))
	}
	if c.removed > 0 {
		parts = append(parts, fmt.Sprintf("removed %d", c.removed))
	}
	if len(parts) == 0 {
		return ""
	}
	message := strings.Join(parts, ", ")
	if c.added == 0 {
		message += " courses on Garmin"
	}
	return strings.ToUpper(message[:1]) + message[1:] + "."
}

// upcomingRoutes returns the routes of workouts not yet completed, in date
// order, each once.
func upcomingRoutes(workouts []*plans.Workout) []pgtype.UUID {
	var routes []pgtype.UUID
	seen := map[pgtype.UUID]bool{}
	for _, w := range workouts {
		if !w.RouteID.Valid || w.CompletedActivityID.Valid || seen[w.RouteID] {
			continue
		}
		seen[w.RouteID] = true
		routes = append(routes, w.RouteID)
	}
	return routes
}

// upcomingRouteDates returns the date of the first workout not yet
// completed of each route.
func upcomingRouteDates(workouts []*plans.Workout) map[pgtype.UUID]time.Time {
	dates := map[pgtype.UUID]time.Time{}
	for _, w := range workouts {
		if !w.RouteID.Valid || w.CompletedActivityID.Valid {
			continue
		}
		if d, ok := dates[w.RouteID]; !ok || w.Date.Before(d) {
			dates[w.RouteID] = w.Date
		}
	}
	return dates
}

// errCourseTooLong is returned for routes with more points than a Garmin
// course takes.
var errCourseTooLong = errors.New("the route is too long for a Garmin course")

// courseChange is what putCourse did.
type courseChange int

const (
	courseUnchanged courseChange = iota
	courseAdded
	courseUpdated
	// The course was deleted and created again, as Garmin wouldn't update
	// it.
	courseReplaced
)

// putCourse puts a route's course on the user's Garmin account. If the
// route's course is already there, existing, it's updated in place, unless
// it's the same, so watches that synced it replace their copy rather than
// keep the old one beside the new. If Garmin won't update it, it's deleted
// and created again.
func (s *Syncer) putCourse(ctx context.Context, userID pgtype.UUID, token string, route *routes.Route, existing *plans.GarminCourse, sent bool) (courseChange, error) {
	course, ok := courseFromRoute(route)
	if !ok {
		return courseUnchanged, errCourseTooLong
	}
	hash := courseHash(course)
	if existing != nil && existing.ContentHash == hash {
		if existing.Sent != sent {
			return courseUnchanged, s.plans.SetGarminCourseSent(ctx, userID, route.ID, sent)
		}
		return courseUnchanged, nil
	}
	if existing != nil {
		err := s.client.UpdateCourse(ctx, token, existing.GarminCourseID, course)
		if err == nil {
			updated := *existing
			updated.ContentHash, updated.Sent = hash, sent
			return courseUpdated, s.plans.UpdateGarminCourse(ctx, userID, &updated)
		}
		if !canReplaceCourse(ctx, err) {
			return courseUnchanged, err
		}
		if !errors.Is(err, garmin.ErrNotFound) {
			s.log.WarnContext(ctx, "Garmin wouldn't update a course, replacing it", slog.String("error", err.Error()))
		}
		// The course is gone, as the user deleted it in Garmin Connect, or
		// Garmin wouldn't update it: it's created again.
		if err := s.removeCourse(ctx, userID, token, existing); err != nil {
			return courseUnchanged, err
		}
	}
	id, err := s.client.CreateCourse(ctx, token, course)
	if err != nil {
		return courseUnchanged, err
	}
	if err := s.plans.AddGarminCourse(ctx, userID, &plans.GarminCourse{RouteID: route.ID, GarminCourseID: id, ContentHash: hash, Sent: sent}); err != nil {
		return courseUnchanged, err
	}
	if existing != nil {
		return courseReplaced, nil
	}
	return courseAdded, nil
}

// canReplaceCourse reports whether a course Garmin failed to update with err
// can be deleted and created again instead: not when the connection was
// rejected, rate limited or cancelled, as those would fail too.
func canReplaceCourse(ctx context.Context, err error) bool {
	return ctx.Err() == nil && !errors.Is(err, garmin.ErrUnauthorized) &&
		!errors.Is(err, garmin.ErrRateLimited) && !errors.Is(err, garmin.ErrPermissionDenied)
}

// ErrNotConnected is returned for users without a Garmin connection.
var ErrNotConnected = errors.New("no Garmin account is connected")

// ErrCoursesNotAllowed is returned when the user doesn't let the app put
// courses on their Garmin account.
var ErrCoursesNotAllowed = errors.New("the Garmin account doesn't allow putting courses on it")

// RouteStatus is whether a route is on the user's Garmin account.
type RouteStatus struct {
	// Whether the route's course is on Garmin.
	OnGarmin bool
	// Whether the user sent it themselves, so it stays until they remove
	// it.
	Sent bool
}

// courseConnection returns the user's connection, if it may put courses on
// their account.
func (s *Syncer) courseConnection(ctx context.Context, userID pgtype.UUID) (*activities.GarminConnection, error) {
	conn, err := s.activities.GetGarminConnection(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNotConnected
	}
	if err != nil {
		return nil, err
	}
	if !slices.Contains(conn.Permissions, garmin.PermissionCourseImport) {
		return nil, ErrCoursesNotAllowed
	}
	return conn, nil
}

// SendRoute puts a route on the user's Garmin account as a course, which
// stays there until they remove it with RemoveRoute.
func (s *Syncer) SendRoute(ctx context.Context, userID, routeID pgtype.UUID) error {
	conn, err := s.courseConnection(ctx, userID)
	if err != nil {
		return err
	}
	unlock := s.lockCalendar(userID)
	defer unlock()
	route, err := s.routes.GetRoute(ctx, userID, routeID)
	if err != nil {
		return err
	}
	existing, err := s.course(ctx, userID, routeID)
	if err != nil {
		return err
	}
	token, err := s.token(ctx, conn)
	if err != nil {
		return err
	}
	_, err = s.putCourse(ctx, userID, token, route, existing, true)
	return err
}

// RemoveRoute removes a route the user sent from their Garmin account. A
// route an upcoming workout runs stays until the workout is past.
func (s *Syncer) RemoveRoute(ctx context.Context, userID, routeID pgtype.UUID) error {
	conn, err := s.courseConnection(ctx, userID)
	if err != nil {
		return err
	}
	unlock := s.lockCalendar(userID)
	defer unlock()
	existing, err := s.course(ctx, userID, routeID)
	if err != nil || existing == nil {
		return err
	}
	today := s.nowFn().UTC().Truncate(24 * time.Hour)
	workouts, err := s.plans.ListUserWorkouts(ctx, userID, today, today.AddDate(0, 0, calendarDays))
	if err != nil {
		return err
	}
	if slices.Contains(upcomingRoutes(workouts), routeID) {
		return s.plans.SetGarminCourseSent(ctx, userID, routeID, false)
	}
	token, err := s.token(ctx, conn)
	if err != nil {
		return err
	}
	return s.removeCourse(ctx, userID, token, existing)
}

// RouteStatus returns whether a route is on the user's Garmin account.
func (s *Syncer) RouteStatus(ctx context.Context, userID, routeID pgtype.UUID) (RouteStatus, error) {
	c, err := s.course(ctx, userID, routeID)
	if err != nil || c == nil {
		return RouteStatus{}, err
	}
	return RouteStatus{OnGarmin: true, Sent: c.Sent}, nil
}

// course returns the course of a route on the user's Garmin account, or nil
// if there's none.
func (s *Syncer) course(ctx context.Context, userID, routeID pgtype.UUID) (*plans.GarminCourse, error) {
	courses, err := s.plans.ListGarminCourses(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, c := range courses {
		if c.RouteID == routeID {
			return c, nil
		}
	}
	return nil, nil
}

func (s *Syncer) removeCourse(ctx context.Context, userID pgtype.UUID, token string, c *plans.GarminCourse) error {
	if err := s.client.DeleteCourse(ctx, token, c.GarminCourseID); err != nil {
		return err
	}
	return s.plans.RemoveGarminCourse(ctx, userID, c.ID)
}

// removeAllCourses removes the courses put on the user's Garmin account,
// when they disconnect.
func (s *Syncer) removeAllCourses(ctx context.Context, userID pgtype.UUID, token string) error {
	courses, err := s.plans.ListGarminCourses(ctx, userID)
	if err != nil {
		return err
	}
	for _, c := range courses {
		if err := s.client.DeleteCourse(ctx, token, c.GarminCourseID); err != nil {
			return err
		}
	}
	return nil
}

// courseFromRoute returns a route as a Garmin course, with points at most
// garmin.MaxCoursePointSpacingMeters apart, and whether it fits in one.
func courseFromRoute(r *routes.Route) (*garmin.Course, bool) {
	path, _ := r.Path()
	if len(path) < 2 {
		return nil, false
	}
	var points []geo.Point
	for i := 1; i < len(path); i++ {
		segment := geo.Densify(path[i-1], path[i], garmin.MaxCoursePointSpacingMeters)
		if i > 1 {
			segment = segment[1:]
		}
		points = append(points, segment...)
		if len(points) > garmin.MaxCoursePoints {
			return nil, false
		}
	}
	course := &garmin.Course{
		CourseName:          courseName(r),
		Description:         truncate(r.Description, 1024),
		DistanceMeters:      math.Round(r.Stats.DistanceMeters*10) / 10,
		ElevationGainMeters: math.Round(r.Stats.ElevationGainMeters*10) / 10,
		ElevationLossMeters: math.Round(r.Stats.ElevationLossMeters*10) / 10,
		ActivityType:        courseActivityType(r),
		CoordinateSystem:    "WGS84",
		GeoPoints:           make([]garmin.CoursePoint, len(points)),
	}
	for i, p := range points {
		point := garmin.CoursePoint{Latitude: round(p.Lat, 6), Longitude: round(p.Lng, 6)}
		if !math.IsNaN(p.Ele) {
			ele := round(p.Ele, 1)
			point.ElevationMeters = &ele
		}
		course.GeoPoints[i] = point
	}
	return course, true
}

// courseName returns the name of a route's course on Garmin.
func courseName(r *routes.Route) string {
	name := strings.TrimSpace(r.Name)
	if name == "" {
		name = "Route"
	}
	return truncate(name, 100)
}

// courseActivityType returns the activity type of a route's course:
// running for routes mostly paved, trail running otherwise.
func courseActivityType(r *routes.Route) string {
	var road, total float64
	for terrain, meters := range r.Stats.TerrainMeters {
		total += meters
		if terrain == geo.TerrainPaved {
			road += meters
		}
	}
	if total > 0 && road > total/2 {
		return garmin.CourseRunning
	}
	return garmin.CourseTrailRunning
}

// courseHash returns a hash of a course as sent, to send it again only when
// it changes.
func courseHash(c *garmin.Course) string {
	data, _ := json.Marshal(c)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func round(v float64, decimals int) float64 {
	scale := math.Pow(10, float64(decimals))
	return math.Round(v*scale) / scale
}
