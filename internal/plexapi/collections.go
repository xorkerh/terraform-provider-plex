// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Collection is one collection in a library. A regular collection holds
// items picked by hand; a smart one (Smart) is filled by Plex from a filter.
type Collection struct {
	RatingKey  string `json:"ratingKey"`
	Title      string `json:"title"`
	Summary    string `json:"summary"`
	Smart      string `json:"smart"` // "1" for smart, absent for regular
	ChildCount int    `json:"childCount"`
	SectionID  int    `json:"librarySectionID"`
	Content    string `json:"content"`        // smart only: the filter, as a server:// URI
	Mode       string `json:"collectionMode"` // absent means "-1", the library default
	Sort       string `json:"collectionSort"` // absent means "0", release date
}

// Item is one movie, show, artist... in a library.
type Item struct {
	RatingKey string `json:"ratingKey"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	Year      int    `json:"year"`
}

// itemType is the number Plex uses for what a library holds. Collections
// need it ("a collection of movies" vs "of shows").
func itemType(libraryType string) (string, error) {
	switch libraryType {
	case "movie":
		return "1", nil
	case "show":
		return "2", nil
	case "artist":
		return "8", nil
	case "photo":
		return "13", nil
	}
	return "", fmt.Errorf("collections aren't supported in %q libraries", libraryType)
}

// libraryURI is how Plex names things inside a server when adding them to
// a collection: server://<machine id>/com.plexapp.plugins.library/<path>.
func libraryURI(machineID, p string) string {
	return "server://" + machineID + "/com.plexapp.plugins.library" + p
}

// itemsURI is the URI for a list of items, e.g. .../library/metadata/1,2,3.
func itemsURI(machineID string, ids []string) string {
	return libraryURI(machineID, "/library/metadata/"+strings.Join(ids, ","))
}

// filterURI is the URI of a smart collection's filter. The filter is the
// query part of a Plex web app library URL, minus "type=", which we add.
func filterURI(machineID, section, typ, filter string) string {
	q := "type=" + typ
	if filter != "" {
		q += "&" + filter
	}
	return libraryURI(machineID, "/library/sections/"+section+"/all?"+q)
}

// IsSmart reports whether Plex fills this collection from a filter.
func (c Collection) IsSmart() bool { return c.Smart == "1" }

// Filter returns a smart collection's filter in the form it was given:
// the query string without the leading type=N.
func (c Collection) Filter() string {
	_, q, ok := strings.Cut(c.Content, "?")
	if !ok {
		return ""
	}
	var keep []string
	for _, part := range strings.Split(q, "&") {
		if !strings.HasPrefix(part, "type=") {
			keep = append(keep, part)
		}
	}
	return strings.Join(keep, "&")
}

// CollectionInput is what Terraform asks for. Exactly one of Items (a
// regular collection) or Filter (a smart one) is used, chosen by Smart.
type CollectionInput struct {
	Section     string // library key
	LibraryType string // "movie", "show"... (from the library)
	Title       string
	Summary     string
	Smart       bool
	Items       []string // rating keys
	Filter      string
}

// CreateCollection makes the collection and returns its rating key.
func (c *Client) CreateCollection(ctx context.Context, machineID string, in CollectionInput) (string, error) {
	typ, err := itemType(in.LibraryType)
	if err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("type", typ)
	q.Set("title", in.Title)
	q.Set("sectionId", in.Section)
	if in.Smart {
		if err := c.CheckFilter(ctx, in.Section, typ, in.Filter); err != nil {
			return "", err
		}
		q.Set("smart", "1")
		q.Set("uri", filterURI(machineID, in.Section, typ, in.Filter))
	} else {
		if len(in.Items) == 0 {
			return "", errors.New("a regular collection needs at least one item")
		}
		q.Set("smart", "0")
		q.Set("uri", itemsURI(machineID, in.Items))
	}
	var r struct {
		MediaContainer struct {
			Metadata []Collection `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.do(ctx, http.MethodPost, "/library/collections", q, nil, &r); err != nil {
		return "", err
	}
	if len(r.MediaContainer.Metadata) == 0 {
		return "", errors.New("the collection was created, but Plex didn't say its id")
	}
	key := r.MediaContainer.Metadata[0].RatingKey
	if in.Summary != "" {
		if err := c.editCollection(ctx, in.Section, key, in.Title, in.Summary); err != nil {
			return key, err
		}
	}
	return key, nil
}

// ListCollections returns every collection in a library.
func (c *Client) ListCollections(ctx context.Context, section string) ([]Collection, error) {
	var r struct {
		MediaContainer struct {
			Metadata []Collection `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/library/sections/"+section+"/collections", &r); err != nil {
		return nil, err
	}
	return r.MediaContainer.Metadata, nil
}

// GetCollection returns one collection, or ErrNotFound.
func (c *Client) GetCollection(ctx context.Context, key string) (*Collection, error) {
	var r struct {
		MediaContainer struct {
			Metadata []Collection `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/library/collections/"+key, &r); err != nil {
		return nil, err
	}
	if len(r.MediaContainer.Metadata) == 0 {
		return nil, fmt.Errorf("collection %s: %w", key, ErrNotFound)
	}
	return &r.MediaContainer.Metadata[0], nil
}

// CollectionItems returns the rating keys in a collection.
func (c *Client) CollectionItems(ctx context.Context, key string) ([]string, error) {
	var r struct {
		MediaContainer struct {
			Metadata []Item `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/library/collections/"+key+"/children", &r); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(r.MediaContainer.Metadata))
	for _, m := range r.MediaContainer.Metadata {
		ids = append(ids, m.RatingKey)
	}
	return ids, nil
}

// OrderCollection puts a regular collection's items in the given order
// (Plex shows it when the collection's sort is custom). It moves each item
// after the one before it, starting from the top, and does nothing if the
// order is already right.
func (c *Client) OrderCollection(ctx context.Context, key string, ids []string) error {
	cur, err := c.CollectionItems(ctx, key)
	if err != nil {
		return err
	}
	if slices.Equal(cur, ids) {
		return nil
	}
	for i, id := range ids {
		var q url.Values
		if i > 0 {
			q = url.Values{"after": {ids[i-1]}}
		}
		if err := c.do(ctx, http.MethodPut, "/library/collections/"+key+"/items/"+id+"/move", q, nil, nil); err != nil {
			return fmt.Errorf("moving item %s: %w", id, err)
		}
	}
	return nil
}

// UpdateCollection brings an existing collection in line with in: title,
// summary, and either its items (adding and removing the difference) or
// its filter.
func (c *Client) UpdateCollection(ctx context.Context, machineID, key string, in CollectionInput) error {
	if err := c.editCollection(ctx, in.Section, key, in.Title, in.Summary); err != nil {
		return err
	}
	if in.Smart {
		typ, err := itemType(in.LibraryType)
		if err != nil {
			return err
		}
		if err := c.CheckFilter(ctx, in.Section, typ, in.Filter); err != nil {
			return err
		}
		q := url.Values{"uri": {filterURI(machineID, in.Section, typ, in.Filter)}}
		return c.do(ctx, http.MethodPut, "/library/collections/"+key+"/items", q, nil, nil)
	}

	have, err := c.CollectionItems(ctx, key)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, id := range in.Items {
		want[id] = true
	}
	var add []string
	for id := range want {
		if !contains(have, id) {
			add = append(add, id)
		}
	}
	// Add before removing, so the collection is never briefly empty in
	// the Plex apps.
	if len(add) > 0 {
		q := url.Values{"uri": {itemsURI(machineID, add)}}
		if err := c.do(ctx, http.MethodPut, "/library/collections/"+key+"/items", q, nil, nil); err != nil {
			return err
		}
	}
	for _, id := range have {
		if !want[id] {
			if err := c.do(ctx, http.MethodDelete, "/library/collections/"+key+"/items/"+id, nil, nil, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// editCollection sets the title and summary, and locks them so Plex's
// metadata agents don't overwrite them later.
func (c *Client) editCollection(ctx context.Context, section, key, title, summary string) error {
	q := url.Values{}
	q.Set("type", "18") // 18 = collection
	q.Set("id", key)
	q.Set("title.value", title)
	q.Set("title.locked", "1")
	q.Set("summary.value", summary)
	q.Set("summary.locked", "1")
	err := c.do(ctx, http.MethodPut, "/library/sections/"+section+"/all", q, nil, nil)
	if errors.Is(err, ErrConflict) {
		return fmt.Errorf("plex refused the title %q: another collection in this library already has it. "+
			"(If that one was deleted outside Terraform, Plex keeps its name until Settings > "+
			"Troubleshooting > Optimize Database.)", title)
	}
	return err
}

// DeleteCollection removes the collection (not the items in it). Already
// gone counts as success.
//
// Plex keeps a deleted collection's title reserved until the database is
// optimized, so a later collection couldn't be renamed to it (409). To
// avoid that, the collection is first renamed to something unique. That
// step is best effort: the delete matters, the rename is a courtesy.
func (c *Client) DeleteCollection(ctx context.Context, key string) error {
	if coll, err := c.GetCollection(ctx, key); err == nil {
		_ = c.editCollection(ctx, fmt.Sprint(coll.SectionID), key, "deleted collection "+key, "")
	} else if errors.Is(err, ErrNotFound) {
		return nil
	}
	err := c.do(ctx, http.MethodDelete, "/library/collections/"+key, nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// ListItems returns everything in a library: its movies, shows, artists...
func (c *Client) ListItems(ctx context.Context, section string) ([]Item, error) {
	var r struct {
		MediaContainer struct {
			Metadata []Item `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/library/sections/"+section+"/all", &r); err != nil {
		return nil, err
	}
	return r.MediaContainer.Metadata, nil
}

// SetCollectionPrefs sets how the collection shows in its library
// (collectionMode) and how its items are ordered (collectionSort). Empty
// values are left as they are. Plex accepts any number here, so callers
// check the values first.
func (c *Client) SetCollectionPrefs(ctx context.Context, key, mode, sort string) error {
	q := url.Values{}
	if mode != "" {
		q.Set("collectionMode", mode)
	}
	if sort != "" {
		q.Set("collectionSort", sort)
	}
	if len(q) == 0 {
		return nil
	}
	return c.do(ctx, http.MethodPut, "/library/metadata/"+key+"/prefs", q, nil, nil)
}

// UploadPoster uploads an image and makes it the collection's poster.
func (c *Client) UploadPoster(ctx context.Context, key string, image []byte) error {
	return c.do(ctx, http.MethodPost, "/library/metadata/"+key+"/posters", nil, image, nil)
}

// PosterUploadPrefix starts the id of an uploaded poster. The rest of the
// id is the SHA-1 of the image file, which is how a plan can tell whether
// the poster in Plex is still the file in the config.
const PosterUploadPrefix = "upload://posters/"

// SelectedPoster returns the id of the poster in use, such as
// "upload://posters/<sha1>" or "default://" (Plex's own collage).
func (c *Client) SelectedPoster(ctx context.Context, key string) (string, error) {
	var r struct {
		MediaContainer struct {
			Metadata []struct {
				RatingKey string `json:"ratingKey"`
				Selected  bool   `json:"selected"`
			} `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/library/metadata/"+key+"/posters", &r); err != nil {
		return "", err
	}
	for _, p := range r.MediaContainer.Metadata {
		if p.Selected {
			return p.RatingKey, nil
		}
	}
	return "", nil
}
