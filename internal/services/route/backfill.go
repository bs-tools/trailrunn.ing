package route

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/routes"
	"github.com/jackc/pgx/v5/pgtype"
)

// backfillPageSize is how many routes the backfill loads at a time, with
// their legs, so a page stays a few megabytes.
const backfillPageSize = 50

// CoverRepository is the route storage BackfillCover needs.
type CoverRepository interface {
	ListRoutesAfter(ctx context.Context, after pgtype.UUID, limit int) ([]*routes.Route, error)
	UpdateStats(ctx context.Context, route *routes.Route) error
}

// BackfillCover computes the land cover along every user's routes again and
// saves it in their stats, for routes saved before land cover was, or before
// their region was imported again with it. Each route is looked up on its
// own, as CoverSections only loads the cover tiles of a few paths at once.
// It returns the number of routes updated.
func BackfillCover(ctx context.Context, log *slog.Logger, repo CoverRepository, router Router) (int, error) {
	var after pgtype.UUID
	updated := 0
	for {
		page, err := repo.ListRoutesAfter(ctx, after, backfillPageSize)
		if err != nil {
			return updated, err
		}
		for _, route := range page {
			after = route.ID
			points, _ := route.Path()
			if len(points) == 0 {
				continue
			}
			sections, err := router.CoverSections(ctx, [][]geo.Point{points})
			if err != nil {
				return updated, fmt.Errorf("failed to look up the land cover of route %x: %w", route.ID.Bytes, err)
			}
			route.Stats.CoverSections = sections[0]
			if err := repo.UpdateStats(ctx, route); err != nil {
				return updated, err
			}
			updated++
		}
		if len(page) < backfillPageSize {
			log.InfoContext(ctx, "Backfilled the land cover of routes", slog.Int("routes", updated))
			return updated, nil
		}
	}
}
