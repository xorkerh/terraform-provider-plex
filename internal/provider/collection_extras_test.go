// SPDX-License-Identifier: MPL-2.0

package provider

import "testing"

func TestCollectionChoices(t *testing.T) {
	for _, c := range []struct{ plex, empty, want string }{
		{"", "-1", "default"}, // Plex leaves the field out until it's set
		{"1", "-1", "hide_items"},
		{"7", "-1", "7"}, // an odd value set outside Terraform is shown as is
		{"", "0", "release"},
	} {
		cs := collectionModes
		if c.empty == "0" {
			cs = collectionSorts
		}
		if got := fromPlex(cs, c.plex, c.empty); got != c.want {
			t.Errorf("fromPlex(%q) = %q, want %q", c.plex, got, c.want)
		}
	}
	if toPlex(collectionSorts, "custom") != "2" || toPlex(collectionModes, "nope") != "" {
		t.Error("toPlex")
	}
}
