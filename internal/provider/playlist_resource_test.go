// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// Regular and smart playlists: create, reorder, edit, import, destroy.
func TestAccPlaylistResource(t *testing.T) {
	lib := testAccItemsLibrary()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccPlaylistDestroyed,
		Steps: []resource.TestStep{
			// 1. Regular in library order; smart with a filter.
			{
				Config: testAccPlaylistConfig(lib, "tf-acc Playlist", "", "local.ids", "year>>=1900"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_playlist.regular", "title", "tf-acc Playlist"),
					resource.TestCheckResourceAttr("plex_playlist.regular", "items.#", "2"),
					resource.TestCheckResourceAttrPair("plex_playlist.regular", "items.0", "data.plex_library_items.test", "items.0.id"),
					resource.TestCheckNoResourceAttr("plex_playlist.regular", "filter"),
					resource.TestCheckResourceAttr("plex_playlist.smart", "filter", "year>>=1900"),
					resource.TestCheckResourceAttr("plex_playlist.smart", "library_id", lib),
					resource.TestCheckResourceAttr("plex_playlist.smart", "type", "video"),
					resource.TestCheckNoResourceAttr("plex_playlist.smart", "items"),
				),
			},
			// 2. Reverse the order, rename, add a summary, change the filter.
			{
				Config: testAccPlaylistConfig(lib, "tf-acc Renamed", "hello", "reverse(local.ids)", "year>>=1901"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_playlist.regular", "title", "tf-acc Renamed"),
					resource.TestCheckResourceAttr("plex_playlist.regular", "summary", "hello"),
					resource.TestCheckResourceAttrPair("plex_playlist.regular", "items.0", "data.plex_library_items.test", "items.1.id"),
					resource.TestCheckResourceAttrPair("plex_playlist.regular", "items.1", "data.plex_library_items.test", "items.0.id"),
					resource.TestCheckResourceAttr("plex_playlist.smart", "filter", "year>>=1901"),
				),
			},
			// 3. Empty it.
			{
				Config: testAccPlaylistConfig(lib, "tf-acc Renamed", "", "[]", "year>>=1901"),
				Check:  resource.TestCheckResourceAttr("plex_playlist.regular", "items.#", "0"),
			},
			// 4. Import both.
			{ResourceName: "plex_playlist.regular", ImportState: true, ImportStateVerify: true},
			{ResourceName: "plex_playlist.smart", ImportState: true, ImportStateVerify: true},
		},
	})
}

// Bad configs are caught at plan time, before anything touches Plex.
func TestAccPlaylistResource_invalid(t *testing.T) {
	cases := map[string]struct{ body, err string }{
		"both":       {`items = ["1"]` + "\n" + `filter = "x=1"` + "\n" + `library_id = "1"`, "Choose regular or smart"},
		"neither":    {``, "Regular or smart"},
		"no library": {`filter = "x=1"`, "Smart playlists need both"},
		"duplicate":  {`items = ["1", "2", "1"]`, "Item listed twice"},
		"bad type":   {`items = []` + "\n" + `type = "movie"`, "Unknown playlist type"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			typ := `type = "video"`
			if name == "bad type" {
				typ = ""
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      fmt.Sprintf("resource \"plex_playlist\" \"x\" {\n  title = \"x\"\n  %s\n  %s\n}\n", typ, c.body),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(c.err),
				}},
			})
		})
	}
}

func testAccPlaylistConfig(lib, title, summary, items, filter string) string {
	return fmt.Sprintf(`
data "plex_library_items" "test" { library_id = %[1]q }

locals {
  ids = slice([for i in data.plex_library_items.test.items : i.id], 0, 2)
}

resource "plex_playlist" "regular" {
  type    = "video"
  title   = %[2]q
  summary = %[3]q
  items   = %[4]s
}

resource "plex_playlist" "smart" {
  type       = "video"
  title      = "tf-acc Smart Playlist"
  library_id = %[1]q
  filter     = %[5]q
}
`, lib, title, summary, items, filter)
}

// After destroy, every playlist the test made must be gone from Plex.
func testAccPlaylistDestroyed(s *terraform.State) error {
	c := plexapi.New(os.Getenv("PLEX_URL"), os.Getenv("PLEX_TOKEN"), "test")
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "plex_playlist" {
			continue
		}
		_, err := c.GetPlaylist(context.Background(), rs.Primary.ID)
		if err == nil {
			return fmt.Errorf("playlist %s still exists after destroy", rs.Primary.ID)
		}
		if !errors.Is(err, plexapi.ErrNotFound) {
			return err
		}
	}
	return nil
}
