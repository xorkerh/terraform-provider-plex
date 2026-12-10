// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Playlist is one of the token owner's playlists. A regular playlist holds
// items in a set order; a smart one is filled by Plex from a library filter.
type Playlist struct {
	RatingKey string `json:"ratingKey"`
	Title     string `json:"title"`
	Summary   string `json:"summary"`
	Smart     bool   `json:"smart"`
	Type      string `json:"playlistType"` // video, audio or photo
	Content   string `json:"content"`      // smart only: library://x/directory/<escaped path>
}

// PlaylistEntry is one place in a playlist. Removing and moving use ID
// (Plex's playlistItemID), not the item's rating key.
type PlaylistEntry struct {
	RatingKey string
	ID        string
}

// PlaylistInput is what Terraform asks for. Smart playlists use Section
// and Filter; regular ones use Items, in order.
type PlaylistInput struct {
	Type        string // video, audio or photo
	Title       string
	Summary     string
	Smart       bool
	Section     string // smart: library key
	LibraryType string // smart: "movie", "show"... (from the library)
	Filter      string
	Items       []string // regular: rating keys, in order, no repeats
}

// PlaylistKinds maps a library type to the playlist type it fills, and to
// the item type a smart playlist lists: a TV library gives episodes, not
// shows; a music library gives tracks, not artists.
var playlistKinds = map[string]struct{ playlist, item string }{
	"movie":  {"video", "1"},
	"show":   {"video", "4"},
	"artist": {"audio", "10"},
	"photo":  {"photo", "13"},
}

// PlaylistTypeFor is the playlist type a library's items make, or "".
func PlaylistTypeFor(libraryType string) string {
	return playlistKinds[libraryType].playlist
}

// SmartSource returns a smart playlist's library key and filter, in the
// form they were given (without type=).
func (p Playlist) SmartSource() (section, filter string) {
	_, esc, ok := strings.Cut(p.Content, "/directory/")
	if !ok {
		return "", ""
	}
	raw, err := url.PathUnescape(esc)
	if err != nil {
		return "", ""
	}
	path, q, _ := strings.Cut(raw, "?")
	section = strings.TrimSuffix(strings.TrimPrefix(path, "/library/sections/"), "/all")
	var keep []string
	for _, part := range strings.Split(q, "&") {
		if part != "" && !strings.HasPrefix(part, "type=") {
			keep = append(keep, part)
		}
	}
	return section, strings.Join(keep, "&")
}

func (c *Client) smartURI(ctx context.Context, machineID string, in PlaylistInput) (string, error) {
	k, ok := playlistKinds[in.LibraryType]
	if !ok {
		return "", fmt.Errorf("smart playlists aren't supported for %q libraries", in.LibraryType)
	}
	if k.playlist != in.Type {
		return "", fmt.Errorf("a %s library makes %s playlists, not %s", in.LibraryType, k.playlist, in.Type)
	}
	if err := c.CheckFilter(ctx, in.Section, k.item, in.Filter); err != nil {
		return "", err
	}
	return filterURI(machineID, in.Section, k.item, in.Filter), nil
}

// CreatePlaylist makes the playlist and returns its rating key. A regular
// playlist is created empty and then filled: Plex leaves a half-made
// playlist behind if a create with items fails, and this way the caller
// always gets the key back to clean up with.
func (c *Client) CreatePlaylist(ctx context.Context, machineID string, in PlaylistInput) (string, error) {
	q := url.Values{"type": {in.Type}, "title": {in.Title}}
	if in.Smart {
		uri, err := c.smartURI(ctx, machineID, in)
		if err != nil {
			return "", err
		}
		q.Set("smart", "1")
		q.Set("uri", uri)
	} else {
		q.Set("smart", "0")
		q.Set("uri", libraryURI(machineID, "/library/metadata/"))
	}
	var r struct {
		MediaContainer struct {
			Metadata []Playlist `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.do(ctx, http.MethodPost, "/playlists", q, nil, &r); err != nil {
		return "", err
	}
	if len(r.MediaContainer.Metadata) == 0 {
		return "", errors.New("the playlist was created, but Plex didn't say its id")
	}
	key := r.MediaContainer.Metadata[0].RatingKey
	if in.Summary != "" {
		if err := c.editPlaylist(ctx, key, in.Title, in.Summary); err != nil {
			return key, err
		}
	}
	if !in.Smart {
		if err := c.setPlaylistItems(ctx, machineID, key, in.Items); err != nil {
			return key, err
		}
	}
	return key, nil
}

// ListPlaylists returns the token owner's playlists. A managed user's
// playlists aren't in the Home owner's list.
func (c *Client) ListPlaylists(ctx context.Context) ([]Playlist, error) {
	var r struct {
		MediaContainer struct {
			Metadata []Playlist `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/playlists", &r); err != nil {
		return nil, err
	}
	return r.MediaContainer.Metadata, nil
}

// GetPlaylist returns one playlist, or ErrNotFound.
func (c *Client) GetPlaylist(ctx context.Context, key string) (*Playlist, error) {
	var r struct {
		MediaContainer struct {
			Metadata []Playlist `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/playlists/"+key, &r); err != nil {
		return nil, err
	}
	if len(r.MediaContainer.Metadata) == 0 {
		return nil, fmt.Errorf("playlist %s: %w", key, ErrNotFound)
	}
	return &r.MediaContainer.Metadata[0], nil
}

// PlaylistEntries returns what's in a playlist, in order.
func (c *Client) PlaylistEntries(ctx context.Context, key string) ([]PlaylistEntry, error) {
	var r struct {
		MediaContainer struct {
			Metadata []struct {
				RatingKey string `json:"ratingKey"`
				ID        int    `json:"playlistItemID"`
			} `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/playlists/"+key+"/items", &r); err != nil {
		return nil, err
	}
	out := make([]PlaylistEntry, 0, len(r.MediaContainer.Metadata))
	for _, m := range r.MediaContainer.Metadata {
		out = append(out, PlaylistEntry{RatingKey: m.RatingKey, ID: fmt.Sprint(m.ID)})
	}
	return out, nil
}

// UpdatePlaylist brings an existing playlist in line with in.
func (c *Client) UpdatePlaylist(ctx context.Context, machineID, key string, in PlaylistInput) error {
	if err := c.editPlaylist(ctx, key, in.Title, in.Summary); err != nil {
		return err
	}
	if in.Smart {
		uri, err := c.smartURI(ctx, machineID, in)
		if err != nil {
			return err
		}
		return c.do(ctx, http.MethodPut, "/playlists/"+key+"/items", url.Values{"uri": {uri}}, nil, nil)
	}
	return c.setPlaylistItems(ctx, machineID, key, in.Items)
}

func (c *Client) editPlaylist(ctx context.Context, key, title, summary string) error {
	q := url.Values{"title": {title}, "summary": {summary}}
	return c.do(ctx, http.MethodPut, "/playlists/"+key, q, nil, nil)
}

// setPlaylistItems makes a regular playlist hold exactly want, in order:
// remove extras, add what's missing, then move entries into place. Plex
// silently ignores adding an item a playlist already holds, so want must
// not repeat an item.
func (c *Client) setPlaylistItems(ctx context.Context, machineID, key string, want []string) error {
	seen := map[string]bool{}
	for _, id := range want {
		if seen[id] {
			return fmt.Errorf("item %s is listed twice; a Plex playlist can hold an item only once", id)
		}
		seen[id] = true
	}
	have, err := c.PlaylistEntries(ctx, key)
	if err != nil {
		return err
	}
	for _, e := range have {
		if seen[e.RatingKey] {
			delete(seen, e.RatingKey) // already there
			continue
		}
		if err := c.do(ctx, http.MethodDelete, "/playlists/"+key+"/items/"+e.ID, nil, nil, nil); err != nil {
			return err
		}
	}
	var add []string
	for _, id := range want {
		if seen[id] {
			add = append(add, id)
		}
	}
	if len(add) > 0 {
		q := url.Values{"uri": {itemsURI(machineID, add)}}
		if err := c.do(ctx, http.MethodPut, "/playlists/"+key+"/items", q, nil, nil); err != nil {
			return err
		}
	}

	entries, err := c.PlaylistEntries(ctx, key)
	if err != nil {
		return err
	}
	if len(entries) != len(want) {
		return fmt.Errorf("playlist %s: expected %d entries after editing, Plex has %d", key, len(want), len(entries))
	}
	for i, id := range want {
		j := i
		for j < len(entries) && entries[j].RatingKey != id {
			j++
		}
		if j == len(entries) {
			return fmt.Errorf("playlist %s: item %s is missing after editing", key, id)
		}
		if j == i {
			continue
		}
		q := url.Values{}
		if i > 0 {
			q.Set("after", entries[i-1].ID) // no "after" moves it to the top
		}
		if err := c.do(ctx, http.MethodPut, "/playlists/"+key+"/items/"+entries[j].ID+"/move", q, nil, nil); err != nil {
			return err
		}
		e := entries[j]
		copy(entries[i+1:j+1], entries[i:j])
		entries[i] = e
	}
	return nil
}

// DeletePlaylist removes the playlist (never its items). Already gone
// counts as success.
func (c *Client) DeletePlaylist(ctx context.Context, key string) error {
	err := c.do(ctx, http.MethodDelete, "/playlists/"+key, nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
