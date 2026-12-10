// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// ArtKind is one kind of image (or sound) an item can have: a poster, a
// background or theme music. Plex keeps a list of choices for each, one of
// them selected, and names an uploaded one after the file's SHA-1.
type ArtKind struct {
	list   string // GET and POST /library/metadata/{key}/{list}
	pick   string // PUT /library/metadata/{key}/{pick}?url=...
	prefix string // id of an upload, before its SHA-1
	Field  string // the field selecting one locks
}

var (
	Poster     = ArtKind{"posters", "poster", "upload://posters/", "thumb"}
	Background = ArtKind{"arts", "art", "upload://art/", "art"} // "art", not "arts"
	Theme      = ArtKind{"themes", "theme", "upload://themes/", "theme"}
)

// ArtChoice is one entry in an item's list of posters (or backgrounds...).
type ArtChoice struct {
	ID       string `json:"ratingKey"`
	Selected bool   `json:"selected"`
}

// UploadSHA1 returns the SHA-1 of an uploaded choice, or "" if Plex (or an
// agent) supplied it.
func (k ArtKind) UploadSHA1(id string) string {
	h, ok := strings.CutPrefix(id, k.prefix)
	if !ok {
		return ""
	}
	return h
}

// IsUpload says whether a choice was uploaded (by anyone) rather than
// supplied by Plex.
func (k ArtKind) IsUpload(id string) bool {
	return strings.HasPrefix(id, "upload://")
}

// ListArt lists an item's choices of one kind.
func (c *Client) ListArt(ctx context.Context, key string, k ArtKind) ([]ArtChoice, error) {
	var r struct {
		MediaContainer struct {
			Metadata []ArtChoice `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/library/metadata/"+key+"/"+k.list, &r); err != nil {
		return nil, err
	}
	return r.MediaContainer.Metadata, nil
}

// SelectedArt returns the id of the choice in use, or "" if none is (an
// item with no theme music, say).
func (c *Client) SelectedArt(ctx context.Context, key string, k ArtKind) (string, error) {
	all, err := c.ListArt(ctx, key, k)
	if err != nil {
		return "", err
	}
	for _, a := range all {
		if a.Selected {
			return a.ID, nil
		}
	}
	return "", nil
}

// UploadArt uploads a file and selects it. Uploading a file that's already
// in the list just selects it again. Plex can't delete an upload: it stays
// in the list.
func (c *Client) UploadArt(ctx context.Context, key string, k ArtKind, file []byte) error {
	return c.do(ctx, http.MethodPost, "/library/metadata/"+key+"/"+k.list, nil, file, nil)
}

// SelectArt selects a choice by id. An empty id means none, which only
// theme music can be. Selecting locks k.Field.
func (c *Client) SelectArt(ctx context.Context, key string, k ArtKind, id string) error {
	if id == "" {
		if k != Theme {
			return fmt.Errorf("item %s: Plex can't have no %s", key, k.pick)
		}
		return c.do(ctx, http.MethodDelete, "/library/metadata/"+key+"/theme", nil, nil, nil)
	}
	return c.do(ctx, http.MethodPut, "/library/metadata/"+key+"/"+k.pick, url.Values{"url": {id}}, nil, nil)
}
