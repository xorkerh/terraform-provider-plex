// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// These run with plain `go test`: no Plex server, no network.

// fakeClient points a Client at h and makes retries instant.
func fakeClient(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New(srv.URL, "test-token", "test")
	c.retryDelay = func(int) time.Duration { return 0 }
	// Send plex.tv calls to the same fake server, keeping the path.
	target, _ := url.Parse(srv.URL)
	c.HTTPClient.Transport = rewriteHost{target: target}
	return c
}

type rewriteHost struct{ target *url.URL }

func (r rewriteHost) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = r.target.Scheme, r.target.Host
	return http.DefaultTransport.RoundTrip(req)
}

func TestErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		status int
		check  func(error) bool
		desc   string
	}{
		{401, func(e error) bool { return strings.Contains(e.Error(), "token") }, "401 mentions the token"},
		{404, func(e error) bool { return errors.Is(e, ErrNotFound) }, "404 is ErrNotFound"},
		{409, func(e error) bool { return errors.Is(e, ErrConflict) }, "409 is ErrConflict"},
		{500, func(e error) bool { return strings.Contains(e.Error(), "HTTP 500: boom") }, "500 shows the body"},
	} {
		c := fakeClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, "boom")
		}))
		if _, err := c.GetServer(context.Background()); err == nil || !tc.check(err) {
			t.Errorf("%s: got %v", tc.desc, err)
		}
	}
}

func TestHeadersSent(t *testing.T) {
	c := fakeClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != "test-token" || r.Header.Get("Accept") != "application/json" {
			w.WriteHeader(401)
			return
		}
		_, _ = io.WriteString(w, `{"MediaContainer":{"friendlyName":"Fake","machineIdentifier":"abc"}}`)
	}))
	s, err := c.GetServer(context.Background())
	if err != nil || s.FriendlyName != "Fake" || s.MachineIdentifier != "abc" {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestRetry(t *testing.T) {
	for _, tc := range []struct {
		method  string
		status  int
		wantTry int32
	}{
		{"GET", 503, 3}, {"GET", 502, 3}, {"GET", 504, 3}, {"GET", 429, 3},
		{"PUT", 503, 3}, {"DELETE", 502, 3},
		{"POST", 503, 3}, {"POST", 429, 3},
		{"POST", 502, 1}, {"POST", 504, 1}, // might have been done: never repeat a create
		{"GET", 500, 1}, {"GET", 400, 1}, {"GET", 404, 1}, {"GET", 401, 1},
	} {
		var tries atomic.Int32
		c := fakeClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tries.Add(1)
			w.WriteHeader(tc.status)
		}))
		_ = c.do(context.Background(), tc.method, "/x", nil, nil, nil)
		if got := tries.Load(); got != tc.wantTry {
			t.Errorf("%s answered %d: tried %d times, want %d", tc.method, tc.status, got, tc.wantTry)
		}
	}
}

func TestRetryRecovers(t *testing.T) {
	var tries atomic.Int32
	c := fakeClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tries.Add(1) < 3 {
			w.WriteHeader(503)
			return
		}
		b, _ := io.ReadAll(r.Body) // the body must be sent again on every try
		if string(b) != `{"urls":["https://a.example.invalid/"]}` {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(201)
	}))
	if err := c.setWebhooks(context.Background(), []string{"https://a.example.invalid/"}); err != nil {
		t.Fatalf("third try should succeed: %v", err)
	}
}

func TestRetryNetworkError(t *testing.T) {
	c := New("http://127.0.0.1:1", "t", "test") // nothing listens on port 1
	c.retryDelay = func(int) time.Duration { return 0 }
	var tries atomic.Int32
	c.HTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		tries.Add(1)
		return http.DefaultTransport.RoundTrip(r)
	})
	if _, err := c.GetServer(context.Background()); err == nil || tries.Load() != 3 {
		t.Errorf("GET with no server: %d tries, err %v", tries.Load(), err)
	}
	tries.Store(0)
	_ = c.do(context.Background(), "POST", "/x", nil, nil, nil)
	if tries.Load() != 1 {
		t.Errorf("POST with no answer was retried (%d tries)", tries.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRetryWait(t *testing.T) {
	c := &Client{}
	for _, tc := range []struct {
		n     int
		after string
		want  time.Duration
	}{
		{1, "", time.Second}, {2, "", 3 * time.Second}, {5, "", 3 * time.Second},
		{1, "7", 7 * time.Second}, {1, "600", 30 * time.Second}, {1, "soon", time.Second},
	} {
		if got := c.retryWait(tc.n, tc.after); got != tc.want {
			t.Errorf("retryWait(%d, %q) = %v, want %v", tc.n, tc.after, got, tc.want)
		}
	}
}

func TestRetryStopsOnCancel(t *testing.T) {
	var tries atomic.Int32
	c := fakeClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries.Add(1)
		w.WriteHeader(503)
	}))
	c.retryDelay = func(int) time.Duration { return time.Hour }
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := c.do(ctx, "GET", "/x", nil, nil, nil); err == nil || time.Since(start) > 5*time.Second || tries.Load() != 1 {
		t.Errorf("cancel during the wait: %d tries, %v, err %v", tries.Load(), time.Since(start), err)
	}
}

// fakeWebhooks is plex.tv's webhook list: GET it, POST {"urls": [...]} to replace it.
func fakeWebhooks(t *testing.T) (*Client, *[]string) {
	var mu sync.Mutex
	urls := []string{}
	c := fakeClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/api/v2/user/webhooks" {
			w.WriteHeader(404)
			return
		}
		switch r.Method {
		case "GET":
			var b strings.Builder
			b.WriteString("[")
			for i, u := range urls {
				if i > 0 {
					b.WriteString(",")
				}
				b.WriteString(`{"url":"` + u + `"}`)
			}
			b.WriteString("]")
			_, _ = io.WriteString(w, b.String())
		case "POST":
			var in struct{ URLs []string }
			if err := jsonDecode(r.Body, &in); err != nil {
				w.WriteHeader(400)
				return
			}
			for _, u := range in.URLs {
				if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
					w.WriteHeader(422)
					return
				}
			}
			urls = in.URLs
			w.WriteHeader(201)
		}
	}))
	return c, &urls
}

func TestWebhooksFake(t *testing.T) {
	c, urls := fakeWebhooks(t)
	ctx := context.Background()
	*urls = []string{"https://by-hand.example.invalid/"}
	a, b := "https://a.example.invalid/", "https://b.example.invalid/"

	var wg sync.WaitGroup // parallel adds must not overwrite each other
	for _, u := range []string{a, b} {
		wg.Add(1)
		go func() { defer wg.Done(); _ = c.AddWebhook(ctx, u) }()
	}
	wg.Wait()
	if len(*urls) != 3 {
		t.Fatalf("after two parallel adds: %v", *urls)
	}
	if err := c.AddWebhook(ctx, a); !errors.Is(err, ErrWebhookExists) {
		t.Errorf("adding twice: %v", err)
	}
	if err := c.DeleteWebhook(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteWebhook(ctx, a); err != nil {
		t.Errorf("second delete: %v", err)
	}
	got, _ := c.Webhooks(ctx)
	if strings.Join(got, " ") != "https://by-hand.example.invalid/ "+b {
		t.Errorf("left: %v", got)
	}
	if err := c.AddWebhook(ctx, "ftp://x.example.invalid/"); err == nil {
		t.Error("ftp: no error")
	}
}

func jsonDecode(r io.Reader, v any) error { return json.NewDecoder(r).Decode(v) }
