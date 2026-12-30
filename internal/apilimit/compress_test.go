package apilimit

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	geov1 "github.com/bs-tools/trailrunn.ing/internal/gen/geo/v1"
	"github.com/bs-tools/trailrunn.ing/internal/gen/geo/v1/geov1connect"
)

// echoGeoService finds a place named like the query.
type echoGeoService struct {
	geov1connect.UnimplementedGeoServiceHandler
}

func (echoGeoService) SearchPlaces(_ context.Context, req *geov1.SearchPlacesRequest) (*geov1.SearchPlacesResponse, error) {
	place := geov1.Place_builder{Name: req.GetQuery()}.Build()
	return geov1.SearchPlacesResponse_builder{Places: []*geov1.Place{place}}.Build(), nil
}

func TestCompression(t *testing.T) {
	t.Parallel()
	server := connect.NewServer()
	geov1connect.RegisterGeoServiceHandler(server, echoGeoService{})
	h := NewHandler(server)

	for name, tt := range map[string]struct {
		queryBytes     int
		plainRequest   bool
		acceptEncoding string
		wantStatus     int
		wantEncoding   string
	}{
		"large response":              {queryBytes: 10_000, acceptEncoding: "gzip, deflate, br", wantStatus: http.StatusOK, wantEncoding: "gzip"},
		"plain request":               {queryBytes: 10_000, plainRequest: true, acceptEncoding: "gzip", wantStatus: http.StatusOK, wantEncoding: "gzip"},
		"small response":              {queryBytes: 10, acceptEncoding: "gzip", wantStatus: http.StatusOK},
		"client not accepting gzip":   {queryBytes: 10_000, plainRequest: true, acceptEncoding: "identity", wantStatus: http.StatusOK},
		"too large once decompressed": {queryBytes: MaxRequestBytes, acceptEncoding: "identity", wantStatus: http.StatusTooManyRequests},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			query := strings.Repeat("a", tt.queryBytes)
			message := `{"query":"` + query + `"}`
			body := bytes.NewBufferString(message)
			if !tt.plainRequest {
				// As the web app compresses them.
				body.Reset()
				zw := gzip.NewWriter(body)
				if _, err := io.WriteString(zw, message); err != nil {
					t.Fatal(err)
				}
				if err := zw.Close(); err != nil {
					t.Fatal(err)
				}
			}
			req := httptest.NewRequest(http.MethodPost, geov1connect.GeoServiceSearchPlacesProcedure, body)
			req.Header.Set("Content-Type", "application/json")
			if !tt.plainRequest {
				req.Header.Set("Content-Encoding", "gzip")
			}
			req.Header.Set("Accept-Encoding", tt.acceptEncoding)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("got status %d, want %d: %s", rec.Code, tt.wantStatus, rec.Body)
			}
			if got := rec.Header().Get("Content-Encoding"); got != tt.wantEncoding {
				t.Errorf("Content-Encoding = %q, want %q", got, tt.wantEncoding)
			}
			if tt.wantStatus != http.StatusOK {
				return
			}
			reader := io.Reader(rec.Body)
			if tt.wantEncoding == "gzip" {
				zr, err := gzip.NewReader(rec.Body)
				if err != nil {
					t.Fatal(err)
				}
				reader = zr
			}
			if got, err := io.ReadAll(reader); err != nil || !strings.Contains(string(got), query) {
				t.Errorf("got a response of %d bytes without the place, error %v", len(got), err)
			}
		})
	}
}
