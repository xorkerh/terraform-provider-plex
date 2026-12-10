// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"os"
	"testing"
)

// Live test: changes ButlerStartHour on the server, then puts it back.
// Only runs with PLEX_PREFS_TEST=1, and only ever against blue.
func TestPrefsRoundTrip(t *testing.T) {
	if os.Getenv("PLEX_PREFS_TEST") != "1" {
		t.Skip("set PLEX_PREFS_TEST=1 (plus PLEX_URL, PLEX_TOKEN) to run")
	}
	c := New(os.Getenv("PLEX_URL"), os.Getenv("PLEX_TOKEN"), "test")
	ctx := context.Background()

	find := func() Pref {
		prefs, err := c.ListPrefs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range prefs {
			if p.ID == "ButlerStartHour" {
				return p
			}
		}
		t.Fatal("ButlerStartHour not found")
		return Pref{}
	}

	before := find()
	t.Logf("%s = %s (default %s, %d choices)", before.ID, before.ValueString(), before.DefaultString(), len(before.Choices()))

	if err := c.SetPrefs(ctx, map[string]string{"ButlerStartHour": "4"}); err != nil {
		t.Fatal(err)
	}
	if got := find().ValueString(); got != "4" {
		t.Errorf("after set: got %q, want 4", got)
	}
	if err := c.SetPrefs(ctx, map[string]string{"NoSuchSetting": "1"}); err == nil {
		t.Error("unknown setting was accepted")
	}
	if err := c.SetPrefs(ctx, map[string]string{"ButlerStartHour": before.ValueString()}); err != nil {
		t.Fatal(err)
	}
	if got := find().ValueString(); got != before.ValueString() {
		t.Errorf("restore: got %q, want %q", got, before.ValueString())
	}
}

func TestChoiceLabels(t *testing.T) {
	got := Pref{EnumValues: "0:Never|1:Every day: at night"}.ChoiceLabels()
	if len(got) != 2 || got["0"] != "Never" || got["1"] != "Every day: at night" {
		t.Errorf("ChoiceLabels = %v", got)
	}
	if got := (Pref{}).ChoiceLabels(); got == nil || len(got) != 0 {
		t.Errorf("no choices: %v", got)
	}
}
