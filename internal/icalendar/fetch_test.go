package icalendar

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestParseURL(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"https://calendar.google.com/calendar/ical/x/basic.ics": "https://calendar.google.com/calendar/ical/x/basic.ics",
		" webcal://p01-caldav.icloud.com/published/2/abc ":      "https://p01-caldav.icloud.com/published/2/abc",
		"http://example.com/cal.ics":                            "",
		"ftp://example.com/cal.ics":                             "",
		"example.com/cal.ics":                                   "",
		"https://localhost/cal.ics":                             "",
		"https://metadata.google.internal/computeMetadata/v1/":  "",
	} {
		got, err := ParseURL(raw)
		if (err == nil) != (want != "") || got != want {
			t.Errorf("ParseURL(%q) = %q, %v, want %q", raw, got, err, want)
		}
	}
}

func TestIsPublic(t *testing.T) {
	t.Parallel()
	for addr, want := range map[string]bool{
		"8.8.8.8":          true,
		"2607:f8b0::1":     true,
		"127.0.0.1":        false,
		"10.1.2.3":         false,
		"192.168.0.1":      false,
		"172.16.5.4":       false,
		"169.254.169.254":  false,
		"100.64.0.1":       false,
		"0.0.0.0":          false,
		"::1":              false,
		"fd00::1":          false,
		"fe80::1":          false,
		"::ffff:127.0.0.1": false,
		"::ffff:10.0.0.1":  false,
		"::ffff:8.8.4.4":   true,
		"255.255.255.255":  false,
		"224.0.0.1":        false,
	} {
		if got := isPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("isPublic(%s) = %v, want %v", addr, got, want)
		}
	}
}

func TestFetchRefusesPrivateAddresses(t *testing.T) {
	t.Parallel()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n"))
	}))
	defer srv.Close()
	client := NewClient(5*time.Second, nil)
	if _, err := Fetch(context.Background(), client, srv.URL); !errors.Is(err, ErrPrivateAddress) {
		t.Errorf("got %v fetching a loopback address, want ErrPrivateAddress", err)
	}
}
