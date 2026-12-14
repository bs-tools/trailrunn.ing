// Package intervals is a client for intervals.icu's API, to put planned
// indoor rides on an athlete's intervals.icu calendar, from which
// intervals.icu sends the coming week's to Zwift.
//
// Athletes authenticate with the API key from their intervals.icu
// settings, sent as the password of HTTP basic authentication with the
// username "API_KEY". The API is documented at
// https://intervals.icu/api-docs.html.
package intervals

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultURL is intervals.icu's API.
const DefaultURL = "https://intervals.icu"

// ErrUnauthorized is returned when intervals.icu rejects the API key, for
// example because the athlete made a new one.
var ErrUnauthorized = errors.New("intervals.icu rejected the API key")

// ErrRateLimited is returned when intervals.icu's rate limit is reached.
var ErrRateLimited = errors.New("intervals.icu rate limit reached")

// maxResponseSize bounds the responses read into memory.
const maxResponseSize = 4 << 20

// Client calls intervals.icu's API.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient creates a Client of the API at baseURL, DefaultURL if empty.
func NewClient(baseURL string, httpClient *http.Client) *Client {
	if baseURL == "" {
		baseURL = DefaultURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{baseURL: strings.TrimSuffix(baseURL, "/"), httpClient: httpClient}
}

// Athlete is an intervals.icu athlete.
type Athlete struct {
	// intervals.icu's ID of the athlete, like "i12345".
	ID   string `json:"id"`
	Name string `json:"name"`
	// The athlete's Zwift user ID, empty if they didn't connect Zwift.
	ZwiftUserID string `json:"zwift_user_id"`
	// Whether intervals.icu puts the athlete's planned workouts on Zwift.
	ZwiftUploadWorkouts bool `json:"zwift_upload_workouts"`
}

// Athlete gets the athlete whose API key it is.
func (c *Client) Athlete(ctx context.Context, apiKey string) (*Athlete, error) {
	var a Athlete
	// The ID 0 is the API key's own athlete.
	if err := c.do(ctx, apiKey, http.MethodGet, "/api/v1/athlete/0", nil, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// Event is a planned workout on an athlete's calendar.
type Event struct {
	// intervals.icu's ID of the event, set in responses.
	ID int64 `json:"id,omitempty"`
	// "WORKOUT" for a planned workout.
	Category string `json:"category"`
	// The local start of the day, like "2026-12-15T00:00:00".
	StartDateLocal string `json:"start_date_local"`
	// The sport, like "VirtualRide".
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// The planned duration.
	MovingTimeSeconds int32 `json:"moving_time,omitempty"`
	Indoor            bool  `json:"indoor,omitempty"`
	// The app's ID of the event, which matches it to update it in place.
	UID string `json:"uid"`
	// The workout file's name, like "Easy ride.zwo", and its contents,
	// which intervals.icu parses into the workout's steps.
	Filename     string `json:"filename,omitempty"`
	FileContents string `json:"file_contents,omitempty"`
}

// UpsertEvents creates the events on the athlete's calendar, or updates
// those with the same UID, and returns them with their IDs, in the same
// order.
func (c *Client) UpsertEvents(ctx context.Context, apiKey string, events []*Event) ([]*Event, error) {
	query := url.Values{"upsertOnUid": {"true"}, "updatePlanApplied": {"false"}}
	var result []*Event
	if err := c.do(ctx, apiKey, http.MethodPost, "/api/v1/athlete/0/events/bulk?"+query.Encode(), events, &result); err != nil {
		return nil, err
	}
	if len(result) != len(events) {
		return nil, fmt.Errorf("intervals.icu returned %d events for %d", len(result), len(events))
	}
	return result, nil
}

// DeleteEvents deletes the events from the athlete's calendar. Events that
// don't exist anymore are skipped.
func (c *Client) DeleteEvents(ctx context.Context, apiKey string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	type doomed struct {
		ID int64 `json:"id"`
	}
	body := make([]doomed, len(ids))
	for i, id := range ids {
		body[i] = doomed{ID: id}
	}
	return c.do(ctx, apiKey, http.MethodPut, "/api/v1/athlete/0/events/bulk-delete", body, nil)
}

func (c *Client) do(ctx context.Context, apiKey, method, path string, body, result any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.SetBasicAuth("API_KEY", apiKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to call intervals.icu: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return fmt.Errorf("failed to read intervals.icu's response: %w", err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return ErrUnauthorized
	case resp.StatusCode == http.StatusTooManyRequests:
		return ErrRateLimited
	case resp.StatusCode >= 300:
		return fmt.Errorf("intervals.icu returned %s: %s", resp.Status, truncate(string(data), 200))
	}
	if result == nil {
		return nil
	}
	if err := json.Unmarshal(data, result); err != nil {
		return fmt.Errorf("failed to decode intervals.icu's response: %w", err)
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
