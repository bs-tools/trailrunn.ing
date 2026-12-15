package icalendar

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// MaxFileSize bounds the calendar files read, as the server has little
// memory. Years of appointments are a few hundred kilobytes.
const MaxFileSize = 5 << 20

// ErrPrivateAddress is returned for links to addresses that aren't on the
// public internet, which the server must not be made to fetch.
var ErrPrivateAddress = errors.New("the calendar link points to a private address")

// ParseURL checks a calendar link a user gave, and returns it as an https
// URL: webcal:// links, which calendar apps use to subscribe, are https.
func ParseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(raw, "webcal://"); ok {
		raw = "https://" + rest
	} else if rest, ok := strings.CutPrefix(raw, "webcals://"); ok {
		raw = "https://" + rest
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", errors.New("the calendar link must be a full https:// or webcal:// address")
	}
	if u.Scheme != "https" {
		return "", errors.New("the calendar link must be an https:// or webcal:// address")
	}
	if host := u.Hostname(); host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") {
		return "", ErrPrivateAddress
	}
	return u.String(), nil
}

// isPublic reports whether an address is on the public internet.
func isPublic(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsGlobalUnicast() && !addr.IsPrivate() &&
		// Carrier-grade NAT, and the cloud metadata server's link-local
		// range, which IsGlobalUnicast already leaves out.
		!netip.MustParsePrefix("100.64.0.0/10").Contains(addr)
}

// NewClient returns a client for fetching calendar links that only
// connects to public addresses, checked when connecting, so a host can't
// resolve to an internal address, like the cloud metadata server, after
// the link was checked, nor redirect to one.
func NewClient(timeout time.Duration, wrap func(http.RoundTripper) http.RoundTripper) *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			addrPort, err := netip.ParseAddrPort(address)
			if err != nil || !isPublic(addrPort.Addr()) {
				return ErrPrivateAddress
			}
			return nil
		},
	}
	var transport http.RoundTripper = &http.Transport{
		// Not through a proxy, which would make the connection to it,
		// rather than to the host, the one checked.
		Proxy:               nil,
		DialContext:         dialer.DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		MaxIdleConns:        10,
		IdleConnTimeout:     90 * time.Second,
	}
	if wrap != nil {
		transport = wrap(transport)
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("the calendar link redirects too often")
			}
			if req.URL.Scheme != "https" {
				return errors.New("the calendar link redirects to an address that isn't https")
			}
			return nil
		},
	}
}

// Fetch downloads a calendar file, at most MaxFileSize. Its errors are
// meant for the user, to fix the link.
func Fetch(ctx context.Context, client *http.Client, link string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/calendar, */*;q=0.5")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrPrivateAddress) {
			return nil, ErrPrivateAddress
		}
		// The link is a secret, which url.Error's message includes, so
		// only the cause is kept, for the user and the logs.
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		netErr, isNetErr := errors.AsType[net.Error](err)
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || (isNetErr && netErr.Timeout()) {
			return nil, errors.New("the calendar link took too long to answer")
		}
		return nil, fmt.Errorf("couldn't reach the calendar link: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return nil, errors.New("the calendar link no longer exists; copy it again from the calendar's sharing settings")
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, errors.New("the calendar link isn't public or secret; copy its secret or public iCal address from the calendar's sharing settings")
	case resp.StatusCode >= 300:
		return nil, fmt.Errorf("the calendar link answered %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("couldn't read the calendar: %w", err)
	}
	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("the calendar is larger than %d MB", MaxFileSize>>20)
	}
	return data, nil
}
