// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

func TestOtherServers(t *testing.T) {
	sh := func(id, user int, mid, name, username string) plexapi.Share {
		s := plexapi.Share{ID: id, InvitedID: user, MachineIdentifier: mid, Name: name}
		s.Invited.Username = username
		return s
	}
	all := []plexapi.Share{
		sh(1, 100, "blue", "Blue", "kid"),
		sh(2, 100, "prod", "Prod", "kid"),
		sh(3, 200, "prod", "Prod", "someone-else"),
	}
	if got := otherServers(all, "blue", 100, ""); !reflect.DeepEqual(got, []string{"Prod"}) {
		t.Errorf("by user id: got %v", got)
	}
	if got := otherServers(all, "blue", 0, "KID"); !reflect.DeepEqual(got, []string{"Prod"}) {
		t.Errorf("by username: got %v", got)
	}
	if got := otherServers(all, "prod", 200, "someone-else"); got != nil {
		t.Errorf("only on this server: got %v", got)
	}
}

func TestRestrictionChanges(t *testing.T) {
	f, d := objectFromFilter(plexapi.Filter{AllowedRatings: []string{"PG", "G"}}, true)
	if d.HasError() {
		t.Fatal(d)
	}
	empty, _ := objectFromFilter(plexapi.Filter{}, true)
	unknown := types.ObjectUnknown(filterAttrTypes(true))
	music := types.ObjectUnknown(filterAttrTypes(false))

	plan := SharedUserResourceModel{AllowSync: types.BoolValue(false), AllowCameraUpload: types.BoolUnknown(),
		MovieFilter: f, TelevisionFilter: unknown, MusicFilter: music}
	want := map[string]string{"allowSync": "0", "filterMovies": "contentRating=G,PG"}
	if got := restrictionChanges(&plan, nil); !reflect.DeepEqual(got, want) {
		t.Errorf("create: got %v, want %v", got, want)
	}

	// Only what differs from the state is sent.
	state := plan
	state.MovieFilter = empty
	plan.TelevisionFilter = empty
	state.TelevisionFilter = empty
	want = map[string]string{"filterMovies": "contentRating=G,PG"}
	if got := restrictionChanges(&plan, &state); !reflect.DeepEqual(got, want) {
		t.Errorf("update: got %v, want %v", got, want)
	}
}
