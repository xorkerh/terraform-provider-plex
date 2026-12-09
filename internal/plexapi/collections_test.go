// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
)

func TestCollectionFilter(t *testing.T) {
	c := Collection{Content: "server://abc/com.plexapp.plugins.library/library/sections/1/all?type=1&title=Splinter&year>>=2000"}
	if got, want := c.Filter(), "title=Splinter&year>>=2000"; got != want {
		t.Errorf("Filter() = %q, want %q", got, want)
	}
}

// Live test against blue: needs PLEX_COLLECTION_TEST=1, PLEX_URL, PLEX_TOKEN,
// and a movie library PLEX_TEST_SECTION holding at least two items.
func TestCollectionLifecycle(t *testing.T) {
	if os.Getenv("PLEX_COLLECTION_TEST") != "1" {
		t.Skip("set PLEX_COLLECTION_TEST=1 (plus PLEX_URL, PLEX_TOKEN, PLEX_TEST_SECTION) to run")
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

	// Regular: create with a, swap to b, check title and summary.
	in := CollectionInput{Section: section, LibraryType: "movie", Title: "tf-test", Summary: "s1", Items: []string{a}}
	key, err := c.CreateCollection(ctx, mid, in)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("created regular collection %s", key)
	defer func() { _ = c.DeleteCollection(ctx, key) }()

	in.Title, in.Summary, in.Items = "tf-test-2", "s2", []string{b}
	if err := c.UpdateCollection(ctx, mid, key, in); err != nil {
		t.Fatal(err)
	}
	got, err := c.GetCollection(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "tf-test-2" || got.Summary != "s2" || got.IsSmart() {
		t.Errorf("after update: %+v", got)
	}
	if ids, _ := c.CollectionItems(ctx, key); !slices.Equal(ids, []string{b}) {
		t.Errorf("items = %v, want [%s]", ids, b)
	}

	// Smart: filter round-trips.
	sin := CollectionInput{Section: section, LibraryType: "movie", Title: "tf-smart", Smart: true, Filter: "year>>=1900"}
	skey, err := c.CreateCollection(ctx, mid, sin)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.DeleteCollection(ctx, skey) }()
	sgot, err := c.GetCollection(ctx, skey)
	if err != nil {
		t.Fatal(err)
	}
	if !sgot.IsSmart() || sgot.Filter() != "year>>=1900" {
		t.Errorf("smart: smart=%v filter=%q", sgot.IsSmart(), sgot.Filter())
	}

	// Delete, then deleting again is fine, and it's really gone.
	for _, k := range []string{key, skey} {
		if err := c.DeleteCollection(ctx, k); err != nil {
			t.Fatal(err)
		}
		if err := c.DeleteCollection(ctx, k); err != nil {
			t.Errorf("second delete: %v", err)
		}
		if _, err := c.GetCollection(ctx, k); !errors.Is(err, ErrNotFound) {
			t.Errorf("after delete: %v", err)
		}
	}
}
