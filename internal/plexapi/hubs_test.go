// SPDX-License-Identifier: MPL-2.0

package plexapi

import "testing"

func TestHubIDs(t *testing.T) {
	if got := CollectionHubID("3", "4703"); got != "custom.collection.3.4703" {
		t.Errorf("CollectionHubID = %q", got)
	}
	for id, want := range map[string]string{
		"custom.collection.3.4703": "4703",
		"custom.collection.3":      "",
		"movie.recentlyadded":      "",
		"video.inprogress":         "",
	} {
		if got := HubCollection(id); got != want {
			t.Errorf("HubCollection(%q) = %q, want %q", id, got, want)
		}
	}
	if !IsPinnedHub("movie.inprogress") || IsPinnedHub("movie.recentlyadded") {
		t.Error("IsPinnedHub")
	}
}
