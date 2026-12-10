// SPDX-License-Identifier: MPL-2.0

// Package plexapi is a small client for the Plex Media Server HTTP API.
// It only knows the calls the provider needs; add them as resources grow.
package plexapi

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Client talks to one Plex Media Server.
type Client struct {
	BaseURL    string // e.g. http://192.168.3.21:32400
	Token      string // X-Plex-Token; never logged
	HTTPClient *http.Client
	UserAgent  string

	webhookMu sync.Mutex // plex.tv replaces the whole webhook list on each write

	asUserMu sync.Mutex
	asUser   map[int]*Client // AsManagedUser's clients, by user id

	// retryDelay is how long to wait before try n+1 (n starts at 1). Tests
	// set it to return 0; nil means the defaults in retryWait.
	retryDelay func(n int) time.Duration
}

// Requests are tried up to maxTries times when Plex or plex.tv has a hiccup.
const maxTries = 3

// retryable says whether an answer (or a failed connection, status 0) is
// worth another try. A POST can create something, so it's only retried when
// the server clearly refused it (429, 503); a 502 or 504 from a proxy might
// mean it was done anyway. GET, PUT and DELETE are safe to repeat.
func retryable(method string, status int) bool {
	if method == http.MethodPost {
		return status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable
	}
	switch status {
	case 0, http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// retryWait is the pause before try n+1: Plex's Retry-After if it sent one
// (capped at 30 s), otherwise 1 s, then 3 s.
func (c *Client) retryWait(n int, retryAfter string) time.Duration {
	if c.retryDelay != nil {
		return c.retryDelay(n)
	}
	if secs, err := strconv.Atoi(retryAfter); err == nil && secs >= 0 {
		return min(time.Duration(secs)*time.Second, 30*time.Second)
	}
	return []time.Duration{time.Second, 3 * time.Second}[min(n, 2)-1]
}

// New returns a client with sane timeouts.
func New(baseURL, token, version string) *Client {
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		Token:      token,
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
		UserAgent:  "terraform-provider-plex/" + version,
	}
}

// ErrNotFound is returned when Plex answers 404. Callers check it with
// errors.Is(err, plexapi.ErrNotFound), e.g. "library already deleted".
var ErrNotFound = errors.New("not found")

// ErrConflict is returned when Plex answers 409, e.g. renaming a collection
// to a title another collection in the library already has.
var ErrConflict = errors.New("conflict")

// do sends one request and, if out is not nil, decodes the JSON answer into it.
// query holds the URL parameters (url.Values handles the %20/%2F encoding and
// lets a key repeat, which Plex uses for several location= folders).
// Plex answers JSON when asked with Accept: application/json.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, in, out any) error {
	u := c.BaseURL + path
	if strings.HasPrefix(path, "https://") {
		u = path // plex.tv calls (sharing) go to Plex's servers, not ours
	}
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var payload []byte
	raw, isRaw := in.([]byte) // a file (poster upload), sent as is
	if isRaw {
		payload = raw
	} else if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("%s %s: encoding JSON: %w", method, path, err)
		}
		payload = b
	}
	for n := 1; ; n++ {
		status, retryAfter, err := c.doOnce(ctx, method, path, u, payload, in != nil, isRaw, out)
		if err == nil || n >= maxTries || !retryable(method, status) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(c.retryWait(n, retryAfter)):
		}
	}
}

// doOnce sends the request once. It returns the HTTP status (0 if there was
// no answer at all) and Retry-After, so do can decide whether to try again.
func (c *Client) doOnce(ctx context.Context, method, path, u string, payload []byte, hasBody, isRaw bool, out any) (int, string, error) {
	var reqBody io.Reader
	if hasBody {
		reqBody = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reqBody)
	if err != nil {
		return -1, "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Token", c.Token)
	req.Header.Set("X-Plex-Product", "terraform-provider-plex")
	req.Header.Set("X-Plex-Client-Identifier", "terraform-provider-plex")
	req.Header.Set("User-Agent", c.UserAgent)

	if isRaw {
		req.Header.Set("Content-Type", "application/octet-stream")
	} else if hasBody {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		status := 0
		if ctx.Err() != nil {
			status = -1 // cancelled or timed out by Terraform: don't retry
		}
		return status, "", fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	st := resp.StatusCode
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	switch {
	case st == http.StatusUnauthorized:
		return st, "", fmt.Errorf("%s %s: 401 unauthorized (is the Plex token right, and does this account own the server?)", method, path)
	case st == http.StatusNotFound:
		return st, "", fmt.Errorf("%s %s: %w", method, path, ErrNotFound)
	case st == http.StatusConflict:
		return st, "", fmt.Errorf("%s %s: %w", method, path, ErrConflict)
	case st >= 300:
		return st, resp.Header.Get("Retry-After"), fmt.Errorf("%s %s: HTTP %d: %.200s", method, path, st, body)
	}
	if out == nil {
		return st, "", nil
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "xml") {
		if err := xml.Unmarshal(body, out); err != nil {
			return st, "", fmt.Errorf("%s %s: decoding XML: %w", method, path, err)
		}
		return st, "", nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return st, "", fmt.Errorf("%s %s: decoding JSON: %w", method, path, err)
	}
	return st, "", nil
}

// get is shorthand for a GET with no parameters.
func (c *Client) get(ctx context.Context, path string, out any) error {
	return c.do(ctx, http.MethodGet, path, nil, nil, out)
}

// Server is the subset of GET / we expose.
type Server struct {
	FriendlyName      string `json:"friendlyName"`
	MachineIdentifier string `json:"machineIdentifier"`
	Version           string `json:"version"`
	Platform          string `json:"platform"`
	PlatformVersion   string `json:"platformVersion"`
}

// GetServer returns the server's identity and version.
func (c *Client) GetServer(ctx context.Context) (*Server, error) {
	var r struct {
		MediaContainer Server `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/", &r); err != nil {
		return nil, err
	}
	return &r.MediaContainer, nil
}

// Library is one library section (Movies, TV Shows, ...).
type Library struct {
	Key       string `json:"key"` // section ID; Plex sends it as a string
	Title     string `json:"title"`
	Type      string `json:"type"` // movie, show, artist, photo
	Agent     string `json:"agent"`
	Scanner   string `json:"scanner"`
	Language  string `json:"language"`
	UUID      string `json:"uuid"`
	Locations []struct {
		Path string `json:"path"`
	} `json:"Location"`
}

// ListLibraries returns every library section on the server.
func (c *Client) ListLibraries(ctx context.Context) ([]Library, error) {
	var r struct {
		MediaContainer struct {
			Directory []Library `json:"Directory"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/library/sections", &r); err != nil {
		return nil, err
	}
	return r.MediaContainer.Directory, nil
}
