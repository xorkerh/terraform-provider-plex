// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// A managed user's playlists. Like the other Home tests it runs only
// against a THROWAWAY account (PLEX_HOME_TEST=1, PLEX_HOME_TOKEN,
// PLEX_HOME_URL) whose server has a movie library with id 1 holding at
// least two movies.
func TestAccPlaylistResource_managed(t *testing.T) {
	tok, srv := os.Getenv("PLEX_HOME_TOKEN"), os.Getenv("PLEX_HOME_URL")
	if os.Getenv("PLEX_HOME_TEST") != "1" || tok == "" || srv == "" {
		t.Skip("set PLEX_HOME_TEST=1, PLEX_HOME_TOKEN (a throwaway account) and PLEX_HOME_URL (a server it owns) to run")
	}
	cfg := func(playlists string) string {
		return fmt.Sprintf(`
provider "plex" {
  url   = %q
  token = %q
}

resource "plex_managed_user" "kid" {
  name = "tf-acc playlist kid"
}

resource "plex_shared_user" "kid" {
  managed_user_id = plex_managed_user.kid.id
  library_ids     = ["1"]
}

data "plex_library_items" "movies" { library_id = "1" }

locals {
  ids = [for i in data.plex_library_items.movies.items : i.id]
}
%s`, srv, tok, playlists)
	}
	regular := func(title, items string) string {
		return fmt.Sprintf(`
resource "plex_playlist" "kid" {
  managed_user_id = plex_shared_user.kid.managed_user_id
  type            = "video"
  title           = %q
  items           = %s
}

resource "plex_playlist" "kid_smart" {
  managed_user_id = plex_shared_user.kid.managed_user_id
  type            = "video"
  title           = "tf-acc kid smart"
  library_id      = "1"
  filter          = "year>>=1900"
}
`, title, items)
	}
	const addr = "plex_playlist.kid"
	var keys []string // the playlists' ids, to check they're really gone
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccManagedShareGone(srv, tok),
		Steps: []resource.TestStep{
			{
				Config: cfg(regular("tf-acc kid list", "[local.ids[0]]")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(addr, "managed_user_id", "plex_managed_user.kid", "id"),
					resource.TestCheckResourceAttr(addr, "items.#", "1"),
					resource.TestCheckResourceAttr("plex_playlist.kid_smart", "filter", "year>>=1900"),
					testAccKidOwnsPlaylists(srv, tok, &keys),
				),
			},
			// Title and order change in place, as the kid.
			{
				Config: cfg(regular("tf-acc kid list 2", "[local.ids[1], local.ids[0]]")),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "title", "tf-acc kid list 2"),
					resource.TestCheckResourceAttrPair(addr, "items.0", "data.plex_library_items.movies", "items.1.id"),
					resource.TestCheckResourceAttrPair(addr, "items.1", "data.plex_library_items.movies", "items.0.id"),
				),
			},
			// The data source finds it among the kid's playlists, not the owner's.
			{
				Config: cfg(regular("tf-acc kid list 2", "[local.ids[1], local.ids[0]]") + `
data "plex_playlist" "kid" {
  managed_user_id = plex_shared_user.kid.managed_user_id
  title           = "tf-acc kid list 2"
}
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.plex_playlist.kid", "id", addr, "id"),
					resource.TestCheckResourceAttr("data.plex_playlist.kid", "items.#", "2"),
				),
			},
			{
				ResourceName: addr, ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs := s.RootModule().Resources[addr]
					return rs.Primary.Attributes["managed_user_id"] + ":" + rs.Primary.ID, nil
				},
			},
			// The owner's own playlists don't include it.
			{
				Config:      cfg(regular("tf-acc kid list 2", "[local.ids[1], local.ids[0]]")) + `data "plex_playlist" "owner" { title = "tf-acc kid list 2" }`,
				ExpectError: regexp.MustCompile(`This account has no playlist`),
			},
			// Removing the playlists (user and share stay) must really delete
			// them. The owner's token can still read them by id, so it checks.
			{
				Config: cfg(""),
				Check:  testAccPlaylistsGone(srv, tok, &keys),
			},
		},
	})
}

// testAccKidOwnsPlaylists: the playlists are the kid's (their token reads
// them) and not in the owner's list. Saves their ids in keys.
func testAccKidOwnsPlaylists(srv, tok string, keys *[]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ctx := context.Background()
		owner := plexapi.New(srv, tok, "test")
		uid, err := strconv.Atoi(s.RootModule().Resources["plex_managed_user.kid"].Primary.ID)
		if err != nil {
			return err
		}
		kid, err := owner.AsManagedUser(ctx, uid)
		if err != nil {
			return err
		}
		mine, err := owner.ListPlaylists(ctx)
		if err != nil {
			return err
		}
		*keys = nil
		for _, name := range []string{"plex_playlist.kid", "plex_playlist.kid_smart"} {
			key := s.RootModule().Resources[name].Primary.ID
			*keys = append(*keys, key)
			if _, err := kid.GetPlaylist(ctx, key); err != nil {
				return fmt.Errorf("%s (%s) as the kid: %w", name, key, err)
			}
			for _, p := range mine {
				if p.RatingKey == key {
					return fmt.Errorf("%s (%s) is in the owner's playlists, not the kid's", name, key)
				}
			}
		}
		return nil
	}
}

func testAccPlaylistsGone(srv, tok string, keys *[]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		owner := plexapi.New(srv, tok, "test")
		for _, key := range *keys {
			_, err := owner.GetPlaylist(context.Background(), key)
			if err == nil {
				return fmt.Errorf("playlist %s still exists after it was removed", key)
			}
			if !errors.Is(err, plexapi.ErrNotFound) {
				return err
			}
		}
		if len(*keys) == 0 {
			return errors.New("no playlist ids were saved")
		}
		return nil
	}
}

func TestPlaylistResource_badManagedUser(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
provider "plex" {
  url   = "http://unused.invalid:32400"
  token = "x"
}

resource "plex_playlist" "x" {
  managed_user_id = "kid"
  type            = "video"
  title           = "x"
  items           = []
}
`,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile("Not a user id"),
		}},
	})
}
