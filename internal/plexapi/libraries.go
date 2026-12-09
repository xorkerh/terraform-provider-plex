// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// LibraryInput is what you send to create or update a library.
type LibraryInput struct {
	Name      string
	Type      string // movie, show, artist, photo (create only; Plex can't change it)
	Agent     string
	Scanner   string // create only
	Language  string
	Locations []string
}

// CreateLibrary makes a new library and returns it, including its new Key.
func (c *Client) CreateLibrary(ctx context.Context, in LibraryInput) (*Library, error) {
	q := url.Values{}
	q.Set("name", in.Name)
	q.Set("type", in.Type)
	q.Set("agent", in.Agent)
	q.Set("scanner", in.Scanner)
	q.Set("language", in.Language)
	for _, loc := range in.Locations {
		q.Add("location", loc) // Add, not Set: one location= per folder
	}

	var r struct {
		MediaContainer struct {
			Directory []Library `json:"Directory"`
		} `json:"MediaContainer"`
	}
	if err := c.do(ctx, http.MethodPost, "/library/sections", q, nil, &r); err != nil {
		return nil, err
	}
	if len(r.MediaContainer.Directory) != 1 {
		return nil, fmt.Errorf("create library %q: expected 1 library in Plex's answer, got %d", in.Name,
			len(r.MediaContainer.Directory))
	}
	return &r.MediaContainer.Directory[0], nil
}

// GetLibrary returns one library by key, or ErrNotFound.
// Plex has no "settings of one library" call, so we list them all and pick ours.
func (c *Client) GetLibrary(ctx context.Context, key string) (*Library, error) {
	libs, err := c.ListLibraries(ctx)
	if err != nil {
		return nil, err
	}
	for _, l := range libs {
		if l.Key == key {
			return &l, nil
		}
	}
	return nil, fmt.Errorf("library %s: %w", key, ErrNotFound)
}

// UpdateLibrary changes name, language and folders. Plex refuses any update
// without the agent (400), so it is always sent.
func (c *Client) UpdateLibrary(ctx context.Context, key string, in LibraryInput) error {
	q := url.Values{}
	q.Set("name", in.Name)
	q.Set("agent", in.Agent)
	q.Set("scanner", in.Scanner)
	q.Set("language", in.Language)
	for _, loc := range in.Locations {
		q.Add("location", loc)
	}
	return c.do(ctx, http.MethodPut, "/library/sections/"+key, q, nil, nil)
}

// DeleteLibrary removes a library. Already gone counts as success.
func (c *Client) DeleteLibrary(ctx context.Context, key string) error {
	err := c.do(ctx, http.MethodDelete, "/library/sections/"+key, nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
