// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"errors"
	"os"
	"testing"
)

// TestShareLifecycle sends a REAL invite, so it only runs when asked, and
// only against blue:
//
//	PLEX_SHARE_TEST=1 PLEX_URL=... PLEX_TOKEN=... PLEX_TEST_USER=... \
//	  go test ./internal/plexapi -run ShareLifecycle -v
func TestShareLifecycle(t *testing.T) {
	if os.Getenv("PLEX_SHARE_TEST") == "" {
		t.Skip("set PLEX_SHARE_TEST=1 to run (sends a real invite)")
	}
	user := os.Getenv("PLEX_TEST_USER")
	if user == "" {
		t.Fatal("PLEX_TEST_USER must be set")
	}
	ctx := context.Background()
	c := New(os.Getenv("PLEX_URL"), os.Getenv("PLEX_TOKEN"), "test")

	srv, err := c.GetServer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if srv.FriendlyName != "plex-blue" {
		t.Fatalf("refusing to share from %q: this test only runs on plex-blue", srv.FriendlyName)
	}
	mid := srv.MachineIdentifier

	id, err := c.CreateShare(ctx, mid, ShareInput{Username: user, LibraryKeys: []int{1}})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("created share %d", id)
	t.Cleanup(func() {
		if err := c.DeleteShare(ctx, mid, id); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	s, err := c.GetShare(ctx, mid, id)
	if err != nil {
		t.Fatalf("new share not found: %v", err)
	}
	t.Logf("found it: accepted=%v all=%v libraries=%d", s.Accepted, s.AllLibraries, len(s.Libraries))

	if err := c.UpdateShare(ctx, mid, id, ShareInput{AllLibraries: true}); err != nil {
		t.Fatal(err)
	}
	if s, err = c.GetShare(ctx, mid, id); err != nil {
		t.Fatal(err)
	}
	if !s.AllLibraries {
		t.Errorf("asked for all libraries, plex.tv says allLibraries=false (%d libraries)",
			len(s.Libraries))
	}

	if err := c.DeleteShare(ctx, mid, id); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetShare(ctx, mid, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("after delete, GetShare said %v, want ErrNotFound", err)
	}
	// A second delete must also succeed: already gone counts as done.
	if err := c.DeleteShare(ctx, mid, id); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}

func TestIsManaged(t *testing.T) {
	var friend, pending, managed Share
	friend.InvitedID, friend.Invited.Username = 5, "friend"
	pending.InvitedEmail = "someone@example.com"
	managed.InvitedID = 7
	if friend.IsManaged() || pending.IsManaged() || !managed.IsManaged() {
		t.Fatalf("IsManaged: friend %v, pending %v, managed %v", friend.IsManaged(), pending.IsManaged(), managed.IsManaged())
	}
}
