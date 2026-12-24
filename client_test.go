package betterauth_test

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	betterauth "github.com/Zytera/better-auth-sdk-go"
)

func TestSetAPIKeyHeader(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c := betterauth.NewClient(&betterauth.Config{BaseURL: srv.URL}, &betterauth.SessionToken{})

	// No key set: header absent.
	if err := c.Do(context.Background(), "GET", "/get-session", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if gotKey != "" {
		t.Fatalf("expected no x-api-key header, got %q", gotKey)
	}

	// Key set: header present.
	c.SetAPIKey("secret-key")
	if err := c.Do(context.Background(), "GET", "/get-session", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if gotKey != "secret-key" {
		t.Fatalf("expected x-api-key=secret-key, got %q", gotKey)
	}

	// Cleared: header absent again.
	c.SetAPIKey("")
	if err := c.Do(context.Background(), "GET", "/get-session", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if gotKey != "" {
		t.Fatalf("expected cleared x-api-key header, got %q", gotKey)
	}
}

func TestSetAPIKeyCustomHeader(t *testing.T) {
	var gotDefault, gotCustom string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotDefault = r.Header.Get("x-api-key")
		gotCustom = r.Header.Get("x-my-api-key")
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c := betterauth.NewClient(
		&betterauth.Config{BaseURL: srv.URL, APIKeyHeader: "x-my-api-key"},
		&betterauth.SessionToken{},
	)
	c.SetAPIKey("secret-key")
	if err := c.Do(context.Background(), "GET", "/get-session", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if gotCustom != "secret-key" {
		t.Fatalf("expected x-my-api-key=secret-key, got %q", gotCustom)
	}
	if gotDefault != "" {
		t.Fatalf("expected no default x-api-key header, got %q", gotDefault)
	}
}

const privatePath = "/tenancy/invitation/by-identifier?identifier=persona%40example.com"

// checkClean fails if s has any part of privatePath's query, or lost the route.
func checkClean(t *testing.T, s string) {
	t.Helper()
	if strings.Contains(s, "persona") || strings.Contains(s, "identifier=") {
		t.Errorf("query leaked: %s", s)
	}
	if !strings.Contains(s, "/tenancy/invitation/by-identifier") {
		t.Errorf("want the route kept: %s", s)
	}
}

func TestDo_UnreachableServerOmitsQuery(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // nobody listens there any more

	c := betterauth.NewClient(&betterauth.Config{BaseURL: srv.URL}, nil)
	err := c.Do(context.Background(), "GET", privatePath, nil, nil)
	if !betterauth.IsNetworkError(err) {
		t.Fatalf("want a network error, got %v", err)
	}
	// Every level: callers may log an unwrapped cause.
	checkClean(t, err.Error())
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		t.Fatalf("want the *url.Error kept in the chain, got %v", err)
	}
	checkClean(t, urlErr.Error())
	if !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("want the cause kept, got %v", err)
	}
}

func TestDo_TimeoutOmitsQuery(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)

	c := betterauth.NewClient(&betterauth.Config{BaseURL: srv.URL, Timeout: 50 * time.Millisecond}, nil)
	err := c.Do(context.Background(), "GET", privatePath, nil, nil)
	if !betterauth.IsTimeoutError(err) {
		t.Fatalf("want a timeout error, got %v", err)
	}
	checkClean(t, err.Error())
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestDo_NestedURLErrorOmitsQuery(t *testing.T) {
	inner := &url.Error{Op: "Get", URL: "http://proxy" + privatePath, Err: errors.New("boom")}
	c := betterauth.NewClient(&betterauth.Config{
		BaseURL: "http://auth.invalid", HTTPClient: &http.Client{Transport: failingTransport{inner}},
	}, nil)
	checkClean(t, c.Do(context.Background(), "GET", privatePath, nil, nil).Error())
}

func TestDo_InvalidPathOmitsQuery(t *testing.T) {
	c := betterauth.NewClient(&betterauth.Config{BaseURL: "http://auth.invalid"}, nil)
	err := c.Do(context.Background(), "GET", "/x?identifier=persona\x7f", nil, nil)
	if err == nil || strings.Contains(err.Error(), "persona") {
		t.Errorf("want an error without the query, got %v", err)
	}
}

func TestDo_DebugLogOmitsQuery(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)

	c := betterauth.NewClient(&betterauth.Config{BaseURL: srv.URL, Debug: true}, nil)
	if err := c.Do(context.Background(), "GET", privatePath, nil, nil); err != nil {
		t.Fatal(err)
	}
	if gotQuery != "identifier=persona%40example.com" {
		t.Errorf("the server must still get the query, got %q", gotQuery)
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 log lines, got %q", lines)
	}
	for _, l := range lines {
		checkClean(t, l)
	}
}
