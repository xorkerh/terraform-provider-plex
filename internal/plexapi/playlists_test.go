// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
)

func TestPlaylistSmartSource(t *testing.T) {
	p := Playlist{Content: "library://x/directory/%2Flibrary%2Fsections%2F1%2Fall%3Ftype%3D1%26title%3DStar%2520Wars%26year%3E%3E%3D2000"}
	sec, f := p.SmartSource()
	if sec != "1" || f != "title=Star%20Wars&year>>=2000" {
		t.Errorf("SmartSource() = %q, %q", sec, f)
	}
	if sec, f := (Playlist{}).SmartSource(); sec != "" || f != "" {
		t.Errorf("regular playlist: %q, %q", sec, f)
	}
}

// Live test against blue: needs PLEX_PLAYLIST_TEST=1, PLEX_URL, PLEX_TOKEN,
// and a movie library PLEX_TEST_SECTION holding at least two items.
func TestPlaylistLifecycle(t *testing.T) {
	if os.Getenv("PLEX_PLAYLIST_TEST") != "1" {
		t.Skip("set PLEX_PLAYLIST_TEST=1 (plus PLEX_URL, PLEX_TOKEN, PLEX_TEST_SECTION) to run")
	}
	c := New(os.Getenv("PLEX_URL"), os.Getenv("PLEX_TOKEN"), "test")
	ctx := context.Background()
	section := os.Getenv("PLEX_TEST_SECTION")

	srv, err := c.GetServer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mid := srv.MachineIdentifier
	items, err := c.ListItems(ctx, section)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) < 2 {
		t.Fatalf("section %s has %d items, need 2", section, len(items))
	}
	a, b := items[0].RatingKey, items[1].RatingKey

	order := func(key string) []string {
		t.Helper()
		es, err := c.PlaylistEntries(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, e := range es {
			ids = append(ids, e.RatingKey)
		}
		return ids
	}

	// Regular: create, then walk through orders that need adds, removes
	// and moves.
	in := PlaylistInput{Type: "video", Title: "tf-test", Summary: "s1", Items: []string{a, b}}
	key, err := c.CreatePlaylist(ctx, mid, in)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("created playlist %s", key)
	defer func() { _ = c.DeletePlaylist(ctx, key) }()
	for _, want := range [][]string{
		{a, b},
		{b, a},
		{a},
		{},
		{b, a},
		{a, b},
	} {
		in.Items = want
		if err := c.UpdatePlaylist(ctx, mid, key, in); err != nil {
			t.Fatalf("to %v: %v", want, err)
		}
		if got := order(key); !slices.Equal(got, want) { // nil and [] count as equal
			t.Errorf("items = %v, want %v", got, want)
		}
	}

	// The same item twice is refused before Plex (which would drop it).
	in.Items = []string{a, a}
	if err := c.UpdatePlaylist(ctx, mid, key, in); err == nil {
		t.Error("duplicate item: no error")
	}
	in.Items = []string{a, b}

	in.Title, in.Summary = "tf-test-2", ""
	if err := c.UpdatePlaylist(ctx, mid, key, in); err != nil {
		t.Fatal(err)
	}
	got, err := c.GetPlaylist(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "tf-test-2" || got.Summary != "" || got.Smart || got.Type != "video" {
		t.Errorf("after edit: %+v", got)
	}

	// Smart: filter round-trips, and changes in place.
	sin := PlaylistInput{Type: "video", Title: "tf-smart", Smart: true, Section: section, LibraryType: "movie", Filter: "year>>=1900"}
	skey, err := c.CreatePlaylist(ctx, mid, sin)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.DeletePlaylist(ctx, skey) }()
	sin.Filter = "year>>=1901"
	if err := c.UpdatePlaylist(ctx, mid, skey, sin); err != nil {
		t.Fatal(err)
	}
	sgot, err := c.GetPlaylist(ctx, skey)
	if err != nil {
		t.Fatal(err)
	}
	if sec, f := sgot.SmartSource(); !sgot.Smart || sec != section || f != "year>>=1901" {
		t.Errorf("smart: smart=%v section=%q filter=%q", sgot.Smart, sec, f)
	}

	// A movie library can't make an audio playlist: refused before Plex.
	if _, err := c.CreatePlaylist(ctx, mid, PlaylistInput{Type: "audio", Title: "x", Smart: true,
		Section: section, LibraryType: "movie"}); err == nil {
		t.Error("audio smart playlist from a movie library: no error")
	}

	for _, k := range []string{key, skey} {
		if err := c.DeletePlaylist(ctx, k); err != nil {
			t.Fatal(err)
		}
		if err := c.DeletePlaylist(ctx, k); err != nil {
			t.Errorf("second delete: %v", err)
		}
		if _, err := c.GetPlaylist(ctx, k); !errors.Is(err, ErrNotFound) {
			t.Errorf("after delete: %v", err)
		}
	}
}
