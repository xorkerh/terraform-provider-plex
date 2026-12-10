// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
)

// Live test against the real plex.tv account: needs PLEX_WEBHOOK_TEST=1 and
// the owner's PLEX_TOKEN (and Plex Pass). It only adds and removes its own
// example.invalid URLs, which can never resolve, and leaves any others.
func TestWebhookLifecycle(t *testing.T) {
	if os.Getenv("PLEX_WEBHOOK_TEST") != "1" {
		t.Skip("set PLEX_WEBHOOK_TEST=1 (plus PLEX_TOKEN) to run; it edits the account's webhooks")
	}
	c := New(os.Getenv("PLEX_URL"), os.Getenv("PLEX_TOKEN"), "test")
	ctx := context.Background()
	a, b := "https://tf-test-a.example.invalid/hook", "https://tf-test-b.example.invalid/hook?x=1&y=2"
	defer func() {
		_ = c.DeleteWebhook(ctx, a)
		_ = c.DeleteWebhook(ctx, b)
	}()

	before, err := c.Webhooks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{a, b} {
		if err := c.AddWebhook(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.AddWebhook(ctx, a); !errors.Is(err, ErrWebhookExists) {
		t.Errorf("adding twice: %v", err)
	}
	got, _ := c.Webhooks(ctx)
	if want := append(slices.Clone(before), a, b); !slices.Equal(got, want) {
		t.Errorf("after adding: %v, want %v", got, want)
	}
	if err := c.DeleteWebhook(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteWebhook(ctx, a); err != nil {
		t.Errorf("second delete: %v", err)
	}
	got, _ = c.Webhooks(ctx)
	if want := append(slices.Clone(before), b); !slices.Equal(got, want) {
		t.Errorf("after deleting a: %v, want %v", got, want)
	}
	if err := c.AddWebhook(ctx, "ftp://tf-test.example.invalid/x"); err == nil {
		t.Error("ftp URL: no error")
	}
}
