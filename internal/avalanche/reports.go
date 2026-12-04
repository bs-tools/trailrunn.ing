package avalanche

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
)

// MaxReportDays is the longest range of days reports can be listed for at
// once, as the API refuses longer ones.
const MaxReportDays = 31

// reportsCacheTTL is how long a list of reports is kept: people submit
// them through the day, so a new one shows up at most this late.
const reportsCacheTTL = 30 * time.Minute

// Report is a trip report of the Mountain Information Network (MIN), where
// backcountry users share the snow, avalanches and weather they saw.
type Report struct {
	ID, Title, Author string
	// Time is when the observations were made.
	Time     time.Time
	Location geo.Point
	// Region is the forecast region, like "Southwest Coast".
	Region string
	// Kinds are what it reports on: "quick", "avalanche", "snowpack",
	// "weather" and "incident".
	Kinds      []string
	PhotoCount int
	// URL is the report on avalanche.ca.
	URL string
}

// ReportDetails are what a report says, which only the report itself
// has, not the list of reports.
type ReportDetails struct {
	// Comment is what the reporter wrote, the comments of each kind of
	// observation in turn.
	Comment string
	// SnowConditions are the conditions they ticked, like "Crusty".
	SnowConditions []string
	// PhotoURL is the first photo's URL, empty if none.
	PhotoURL string
}

type reportsKey struct{ from, to string }

type reportsEntry struct {
	reports []Report
	expires time.Time
}

// reportURL is the page of a report on avalanche.ca.
func reportURL(id string) string {
	return "https://avalanche.ca/mountain-information-network/submissions/" + url.PathEscape(id)
}

// Reports returns the reports of the days from and to, local dates
// (YYYY-MM-DD) at most MaxReportDays apart, across Canada, the most recent
// first. They're cached for a while.
func (c *Client) Reports(ctx context.Context, from, to string) ([]Report, error) {
	key := reportsKey{from, to}
	now := c.nowFn()
	c.mu.Lock()
	entry, ok := c.reports[key]
	c.mu.Unlock()
	if ok && now.Before(entry.expires) {
		return entry.reports, nil
	}
	var reports []Report
	// Pages are 50 reports, and a busy month in midwinter has a few
	// hundred, so this bounds the requests.
	const maxPages = 10
	for page := 1; page <= maxPages; page++ {
		query := url.Values{}
		query.Set("fromdate", from)
		query.Set("todate", to)
		query.Set("page", fmt.Sprint(page))
		var list reportList
		if err := c.get(ctx, "/min/en/submissions?"+query.Encode(), &list); err != nil {
			return nil, fmt.Errorf("failed to list trip reports: %w", err)
		}
		for _, r := range list.Items.Data {
			t, _ := time.Parse(time.RFC3339Nano, r.Datetime)
			report := Report{
				ID:         r.ID,
				Title:      strings.TrimSpace(r.Title),
				Author:     r.Username,
				Time:       t,
				Location:   geo.Point{Lat: r.Location.Latitude, Lng: r.Location.Longitude},
				Region:     r.Region,
				PhotoCount: r.ImageCount,
				URL:        reportURL(r.ID),
			}
			for _, kind := range []string{"quick", "avalanche", "snowpack", "weather", "incident"} {
				if r.Observations[kind] > 0 {
					report.Kinds = append(report.Kinds, kind)
				}
			}
			reports = append(reports, report)
		}
		if page >= list.TotalPages {
			break
		}
	}
	slices.SortStableFunc(reports, func(a, b Report) int { return b.Time.Compare(a.Time) })
	c.mu.Lock()
	defer c.mu.Unlock()
	// Few ranges are asked for, today's and maybe a day either side, so
	// expired ones are simply dropped.
	for k, e := range c.reports {
		if !now.Before(e.expires) {
			delete(c.reports, k)
		}
	}
	c.reports[key] = reportsEntry{reports: reports, expires: now.Add(reportsCacheTTL)}
	return reports, nil
}

type reportList struct {
	Items struct {
		Data []struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			Datetime string `json:"datetime"`
			Username string `json:"username"`
			Location struct {
				Latitude  float64 `json:"latitude"`
				Longitude float64 `json:"longitude"`
			} `json:"location"`
			Region       string         `json:"region"`
			Observations map[string]int `json:"observations"`
			ImageCount   int            `json:"imageCount"`
		} `json:"data"`
	} `json:"items"`
	TotalPages int `json:"totalPages"`
}

// ReportDetails returns what a report says. Reports rarely change once
// submitted, so they're cached with the forecasts' lifetime.
func (c *Client) ReportDetails(ctx context.Context, id string) (ReportDetails, error) {
	now := c.nowFn()
	c.mu.Lock()
	entry, ok := c.details[id]
	c.mu.Unlock()
	if ok && now.Before(entry.expires) {
		return entry.details, nil
	}
	var r struct {
		Images []struct {
			URL string `json:"url"`
		} `json:"images"`
		Observations map[string]json.RawMessage `json:"observations"`
	}
	if err := c.get(ctx, "/min/en/submissions/"+url.PathEscape(id), &r); err != nil {
		return ReportDetails{}, fmt.Errorf("failed to get trip report: %w", err)
	}
	var d ReportDetails
	if len(r.Images) > 0 {
		d.PhotoURL = r.Images[0].URL
	}
	var comments []string
	for _, kind := range []string{"quick", "avalanche", "snowpack", "weather", "incident"} {
		raw, ok := r.Observations[kind]
		if !ok {
			continue
		}
		var obs struct {
			Comment        string   `json:"comment"`
			SnowConditions []string `json:"snowConditions"`
		}
		// Observations of other shapes, like a list of avalanches, have no
		// comment of their own to show.
		if json.Unmarshal(raw, &obs) != nil {
			continue
		}
		if comment := strings.TrimSpace(obs.Comment); comment != "" {
			comments = append(comments, comment)
		}
		for _, cond := range obs.SnowConditions {
			d.SnowConditions = append(d.SnowConditions, humanize(cond))
		}
	}
	d.Comment = strings.Join(comments, "\n\n")
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.details) >= maxCacheEntries {
		for k := range c.details {
			delete(c.details, k)
			if len(c.details) < maxCacheEntries {
				break
			}
		}
	}
	c.details[id] = detailsEntry{details: d, expires: now.Add(cacheTTL)}
	return d, nil
}

type detailsEntry struct {
	details ReportDetails
	expires time.Time
}

// humanize turns an identifier like "windAffected" into "Wind affected".
func humanize(id string) string {
	var b strings.Builder
	for i, r := range id {
		switch {
		case i == 0:
			b.WriteRune(unicode.ToUpper(r))
		case unicode.IsUpper(r):
			b.WriteRune(' ')
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// get gets a path of the API into v.
func (c *Client) get(ctx context.Context, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(v); err != nil {
		return fmt.Errorf("failed to decode response: %w", err)
	}
	return nil
}
