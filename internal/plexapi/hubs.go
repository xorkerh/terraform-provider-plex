// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Hub is one row of a library's Recommended tab (and, if promoted, of the
// Home screen). Plex calls them hubs. The three flags are the switches in
// Plex's "Manage Recommendations" screen.
type Hub struct {
	Identifier  string `json:"identifier"`
	Title       string `json:"title"`
	Recommended bool   `json:"promotedToRecommended"`
	OwnHome     bool   `json:"promotedToOwnHome"`
	SharedHome  bool   `json:"promotedToSharedHome"`
}

// collectionHubPrefix is how Plex names the row made from a collection:
// custom.collection.<section>.<collection rating key>.
const collectionHubPrefix = "custom.collection."

// CollectionHubID is the row id Plex gives a collection's row.
func CollectionHubID(section, collection string) string {
	return collectionHubPrefix + section + "." + collection
}

// HubCollection returns the collection a row was made from, or "" for a
// built-in row.
func HubCollection(id string) string {
	rest, ok := strings.CutPrefix(id, collectionHubPrefix)
	if !ok {
		return ""
	}
	_, key, ok := strings.Cut(rest, ".")
	if !ok {
		return ""
	}
	return key
}

// IsPinnedHub is true for Continue Watching (video.inprogress,
// movie.inprogress, ...), which Plex keeps first: moving it is a 400.
func IsPinnedHub(id string) bool { return strings.HasSuffix(id, ".inprogress") }

func hubPath(section string) string { return "/hubs/sections/" + url.PathEscape(section) + "/manage" }

func hubFlags(h Hub) url.Values {
	b := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	return url.Values{
		"promotedToRecommended": {b(h.Recommended)},
		"promotedToOwnHome":     {b(h.OwnHome)},
		"promotedToSharedHome":  {b(h.SharedHome)},
	}
}

// Hubs lists a library's rows in the order Plex shows them.
func (c *Client) Hubs(ctx context.Context, section string) ([]Hub, error) {
	var r struct {
		MediaContainer struct {
			Hub []Hub `json:"Hub"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, hubPath(section), &r); err != nil {
		return nil, err
	}
	return r.MediaContainer.Hub, nil
}

// SetHub sets an existing row's three switches.
func (c *Client) SetHub(ctx context.Context, section string, h Hub) error {
	return c.do(ctx, http.MethodPut, hubPath(section)+"/"+url.PathEscape(h.Identifier), hubFlags(h), nil, nil)
}

// AddCollectionHub makes a row from a collection, with h's switches.
func (c *Client) AddCollectionHub(ctx context.Context, section, collection string, h Hub) error {
	q := hubFlags(h)
	q.Set("metadataItemId", collection)
	return c.do(ctx, http.MethodPost, hubPath(section), q, nil, nil)
}

// RemoveHub removes a collection's row (the collection itself stays).
func (c *Client) RemoveHub(ctx context.Context, section, id string) error {
	return c.do(ctx, http.MethodDelete, hubPath(section)+"/"+url.PathEscape(id), nil, nil, nil)
}

// MoveHub puts a row right after another one, or at the top if after is "".
func (c *Client) MoveHub(ctx context.Context, section, id, after string) error {
	var q url.Values
	if after != "" {
		q = url.Values{"after": {after}}
	}
	if err := c.do(ctx, http.MethodPut, hubPath(section)+"/"+url.PathEscape(id)+"/move", q, nil, nil); err != nil {
		return fmt.Errorf("moving row %s: %w", id, err)
	}
	return nil
}

// ResetHubs puts a library's rows back to Plex's defaults, removing
// collection rows.
func (c *Client) ResetHubs(ctx context.Context, section string) error {
	return c.do(ctx, http.MethodDelete, hubPath(section), nil, nil, nil)
}
