// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// metadataTypes maps an item's type to the number Plex wants in ?type= when
// editing it. (Same numbers as in filter URIs.)
var metadataTypes = map[string]string{
	"movie": "1", "show": "2", "season": "3", "episode": "4",
	"artist": "8", "album": "9", "track": "10", "photo": "13",
}

// Tag is one entry in an item's Label (or Genre, Collection...) list.
type Tag struct {
	Tag string `json:"tag"`
}

// ItemDetail is one item as /library/metadata/<key> describes it.
type ItemDetail struct {
	RatingKey string      `json:"ratingKey"`
	Type      string      `json:"type"`
	Title     string      `json:"title"`
	Year      int         `json:"year"`
	SectionID json.Number `json:"librarySectionID"`
	Label     []Tag       `json:"Label"`
}

// Labels returns the item's labels. Plex shows them with the first letter
// capitalized ("kids" reads back as "Kids"), so compare them ignoring case.
func (it ItemDetail) Labels() []string {
	out := make([]string, 0, len(it.Label))
	for _, l := range it.Label {
		out = append(out, l.Tag)
	}
	return out
}

// GetItem reads one item. It returns ErrNotFound if there is no such item.
func (c *Client) GetItem(ctx context.Context, key string) (*ItemDetail, error) {
	if _, err := strconv.Atoi(key); err != nil {
		return nil, fmt.Errorf("item id %q: must be a number (a rating key)", key)
	}
	var r struct {
		MediaContainer struct {
			Metadata []ItemDetail `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/library/metadata/"+key, &r); err != nil {
		return nil, err
	}
	if len(r.MediaContainer.Metadata) == 0 {
		return nil, ErrNotFound
	}
	return &r.MediaContainer.Metadata[0], nil
}

// FindItems returns the items in a library whose title is exactly title,
// ignoring case, and (if year isn't 0) whose year matches. Plex's own
// ?title= search is fuzzy about punctuation (it misses "P.A.N.I.C.S." for
// "panics" and vice versa), so this lists the library and compares here.
func (c *Client) FindItems(ctx context.Context, section, title string, year int) ([]Item, error) {
	all, err := c.ListItems(ctx, section)
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, it := range all {
		if strings.EqualFold(it.Title, title) && (year == 0 || it.Year == year) {
			out = append(out, it)
		}
	}
	return out, nil
}

// editItem sends one edit to an item, the way the Plex web app does:
// PUT /library/sections/<section>/all?type=<n>&id=<key>&...
func (c *Client) editItem(ctx context.Context, it *ItemDetail, q url.Values) error {
	typ, ok := metadataTypes[it.Type]
	if !ok {
		return fmt.Errorf("item %s: Plex type %q can't be edited here", it.RatingKey, it.Type)
	}
	if it.SectionID == "" {
		return fmt.Errorf("item %s: Plex didn't say which library it's in", it.RatingKey)
	}
	q.Set("type", typ)
	q.Set("id", it.RatingKey)
	return c.do(ctx, http.MethodPut, "/library/sections/"+it.SectionID.String()+"/all", q, nil, nil)
}

// AddLabels adds labels to an item, leaving its other labels alone. It also
// locks the label field, so a metadata refresh can't change it.
func (c *Client) AddLabels(ctx context.Context, it *ItemDetail, labels []string) error {
	if len(labels) == 0 {
		return nil
	}
	q := url.Values{}
	for i, l := range labels {
		q.Set(fmt.Sprintf("label[%d].tag.tag", i), l)
	}
	q.Set("label.locked", "1")
	return c.editItem(ctx, it, q)
}

// RemoveLabels removes labels from an item, ignoring case, and leaves the
// rest. Plex reads the list as comma-separated and then decodes each name
// once more, so each name is escaped here first: that's what lets a label
// with a comma in it be removed at all.
func (c *Client) RemoveLabels(ctx context.Context, it *ItemDetail, labels []string) error {
	if len(labels) == 0 {
		return nil
	}
	names := make([]string, len(labels))
	for i, l := range labels {
		names[i] = escapeAll(l)
	}
	return c.editItem(ctx, it, url.Values{"label[].tag.tag-": {strings.Join(names, ",")}})
}

// escapeAll percent-encodes every byte except letters, digits and -_.~
// (url.QueryEscape leaves commas alone and turns spaces into "+", which
// Plex's second decode wouldn't undo).
func escapeAll(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.IndexByte("-_.~", ch) >= 0 {
			b.WriteByte(ch)
		} else {
			fmt.Fprintf(&b, "%%%02X", ch)
		}
	}
	return b.String()
}
