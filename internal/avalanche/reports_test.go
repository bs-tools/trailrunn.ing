package avalanche

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const reportsPage1 = `{"itemCount":2,"items":{"data":[
 {"id":"a","title":" Older ","datetime":"2026-11-28T19:00:57.714Z","username":"jl","location":{"latitude":50.3,"longitude":-122.4},
  "region":"Southwest Coast","observations":{"avalanche":0,"quick":1,"snowpack":0,"weather":0,"incident":0},"imageCount":2}
]},"page":1,"pageSize":1,"totalPages":2}`

const reportsPage2 = `{"itemCount":2,"items":{"data":[
 {"id":"b","title":"Newer","datetime":"2026-12-02T19:00:00Z","username":"pk","location":{"latitude":49.8,"longitude":-123.0},
  "region":"Sea to Sky","observations":{"avalanche":1,"quick":1},"imageCount":0}
]},"page":2,"pageSize":1,"totalPages":2}`

const reportDetails = `{"submissionID":"a","images":[{"url":"https://res.cloudinary.com/x.jpg"}],
 "observations":{"quick":{"comment":"Rode Aussie couloir.","snowConditions":["crusty","windAffected"]},
  "avalanche":[{"comment":"not an object"}]}}`

func TestReports(t *testing.T) {
	t.Parallel()
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		switch {
		case r.URL.Path == "/min/en/submissions" && r.URL.Query().Get("page") == "1":
			if r.URL.Query().Get("fromdate") != "2026-11-20" || r.URL.Query().Get("todate") != "2026-12-05" {
				t.Errorf("got query %v", r.URL.Query())
			}
			_, _ = w.Write([]byte(reportsPage1))
		case r.URL.Path == "/min/en/submissions" && r.URL.Query().Get("page") == "2":
			_, _ = w.Write([]byte(reportsPage2))
		case r.URL.Path == "/min/en/submissions/a":
			_, _ = w.Write([]byte(reportDetails))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL, srv.Client())

	reports, err := c.Reports(context.Background(), "2026-11-20", "2026-12-05")
	if err != nil {
		t.Fatalf("Reports: %v", err)
	}
	if len(reports) != 2 || reports[0].ID != "b" || reports[1].Title != "Older" {
		t.Fatalf("got %+v, want both pages, the newest first", reports)
	}
	if got := reports[0].Kinds; len(got) != 2 || got[0] != "quick" || got[1] != "avalanche" {
		t.Errorf("got kinds %v", got)
	}
	if reports[1].URL != "https://avalanche.ca/mountain-information-network/submissions/a" || reports[1].PhotoCount != 2 {
		t.Errorf("got %+v", reports[1])
	}
	if _, err := c.Reports(context.Background(), "2026-11-20", "2026-12-05"); err != nil || requests != 2 {
		t.Errorf("second call: %v after %d requests, want it cached", err, requests)
	}

	d, err := c.ReportDetails(context.Background(), "a")
	if err != nil {
		t.Fatalf("ReportDetails: %v", err)
	}
	if d.Comment != "Rode Aussie couloir." || d.PhotoURL != "https://res.cloudinary.com/x.jpg" ||
		len(d.SnowConditions) != 2 || d.SnowConditions[1] != "Wind affected" {
		t.Errorf("got %+v", d)
	}
	if _, err := c.ReportDetails(context.Background(), "missing"); err == nil {
		t.Error("ReportDetails of a missing report succeeded")
	}
}
