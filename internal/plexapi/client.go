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
	var reqBody io.Reader
	raw, isRaw := in.([]byte) // a file (poster upload), sent as is
	if isRaw {
		reqBody = bytes.NewReader(raw)
	} else if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("%s %s: encoding JSON: %w", method, path, err)
		}
		reqBody = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reqBody)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Token", c.Token)
	req.Header.Set("X-Plex-Product", "terraform-provider-plex")
	req.Header.Set("X-Plex-Client-Identifier", "terraform-provider-plex")
	req.Header.Set("User-Agent", c.UserAgent)

	if isRaw {
		req.Header.Set("Content-Type", "application/octet-stream")
	} else if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("%s %s: 401 unauthorized (is the Plex token right, and does this account own the server?)", method, path)
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%s %s: %w", method, path, ErrNotFound)
	case resp.StatusCode == http.StatusConflict:
		return fmt.Errorf("%s %s: %w", method, path, ErrConflict)
	case resp.StatusCode >= 300:
		return fmt.Errorf("%s %s: HTTP %d: %.200s", method, path, resp.StatusCode, body)
	}
	if out == nil {
		return nil
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "xml") {
		if err := xml.Unmarshal(body, out); err != nil {
			return fmt.Errorf("%s %s: decoding XML: %w", method, path, err)
		}
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%s %s: decoding JSON: %w", method, path, err)
	}
	return nil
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
