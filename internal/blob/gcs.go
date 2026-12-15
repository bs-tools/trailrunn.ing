package blob

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/oauth2/google"
)

// gcsURL is the base URL of the Cloud Storage JSON API.
const gcsURL = "https://storage.googleapis.com"

// maxObjectBytes limits the size of objects read from Cloud Storage.
const maxObjectBytes = 64 << 20

// GCS stores objects in a Google Cloud Storage bucket, using the JSON API.
type GCS struct {
	bucket  string
	baseURL string
	client  *http.Client
}

var _ Versioned = (*GCS)(nil)

// NewGCS creates a store in the bucket. It authenticates with the
// application default credentials, such as the service account of a Cloud
// Run service.
func NewGCS(ctx context.Context, bucket string) (*GCS, error) {
	client, err := google.DefaultClient(ctx, "https://www.googleapis.com/auth/devstorage.read_write")
	if err != nil {
		return nil, fmt.Errorf("failed to get Google credentials: %w", err)
	}
	return NewGCSWithClient(bucket, gcsURL, client), nil
}

// NewGCSWithClient creates a store in the bucket of the Cloud Storage JSON
// API at baseURL, making requests with client, e.g. for tests.
func NewGCSWithClient(bucket, baseURL string, client *http.Client) *GCS {
	return &GCS{bucket: bucket, baseURL: baseURL, client: client}
}

// objectURL returns the URL of an object's metadata. Object names are a
// single path segment, with slashes escaped.
func (g *GCS) objectURL(key string) string {
	return g.baseURL + "/storage/v1/b/" + url.PathEscape(g.bucket) + "/o/" + strings.ReplaceAll(url.PathEscape(key), "/", "%2F")
}

func (g *GCS) Put(ctx context.Context, key string, data []byte, contentType string) error {
	return g.put(ctx, key, data, contentType, nil)
}

func (g *GCS) PutIfGeneration(ctx context.Context, key string, data []byte, contentType string, generation int64) error {
	return g.put(ctx, key, data, contentType, &generation)
}

// put uploads an object, if generation isn't nil only if it's still at
// that generation, as Cloud Storage checks ifGenerationMatch atomically.
func (g *GCS) put(ctx context.Context, key string, data []byte, contentType string, generation *int64) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	query := url.Values{"uploadType": {"media"}, "name": {key}}
	if generation != nil {
		query.Set("ifGenerationMatch", strconv.FormatInt(*generation, 10))
	}
	u := g.baseURL + "/upload/storage/v1/b/" + url.PathEscape(g.bucket) + "/o?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to upload %s: %w", key, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusPreconditionFailed && generation != nil:
		return ErrConflict
	default:
		return fmt.Errorf("failed to upload %s: %w", key, statusError(resp))
	}
}

func (g *GCS) Get(ctx context.Context, key string) ([]byte, error) {
	data, _, err := g.GetGeneration(ctx, key)
	return data, err
}

func (g *GCS) GetGeneration(ctx context.Context, key string) ([]byte, int64, error) {
	if err := ValidateKey(key); err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.objectURL(key)+"?alt=media", nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to download %s: %w", key, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, 0, ErrNotFound
	default:
		return nil, 0, fmt.Errorf("failed to download %s: %w", key, statusError(resp))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxObjectBytes+1))
	if err != nil {
		return nil, 0, fmt.Errorf("failed to download %s: %w", key, err)
	}
	if len(data) > maxObjectBytes {
		return nil, 0, fmt.Errorf("object %s is larger than %d bytes", key, maxObjectBytes)
	}
	// Downloads have the object's generation in a header.
	generation, err := strconv.ParseInt(resp.Header.Get("X-Goog-Generation"), 10, 64)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to download %s: no generation: %w", key, err)
	}
	return data, generation, nil
}

func (g *GCS) Delete(ctx context.Context, key string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, g.objectURL(key), nil)
	if err != nil {
		return err
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete %s: %w", key, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("failed to delete %s: %w", key, statusError(resp))
	}
	return nil
}

// statusError describes an unexpected response.
func statusError(resp *http.Response) error {
	message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return fmt.Errorf("status %d: %s", resp.StatusCode, bytes.TrimSpace(message))
}
