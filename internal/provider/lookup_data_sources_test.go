// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// plex_collection and plex_playlist find what a resource made, by title
// in another case, and say plainly when nothing matches.
func TestAccLookupDataSources(t *testing.T) {
	lib := testAccItemsLibrary()
	made := fmt.Sprintf(`
data "plex_library_items" "test" { library_id = %[1]q }

locals {
  ids = slice([for i in data.plex_library_items.test.items : i.id], 0, 2)
}

resource "plex_collection" "made" {
  library_id = %[1]q
  title      = "tf-acc Lookup"
  summary    = "found me"
  items      = local.ids
}

resource "plex_playlist" "made" {
  type  = "video"
  title = "tf-acc Lookup"
  items = reverse(local.ids)
}
`, lib)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			testAccPlaylistDestroyed, testAccCollectionDestroyed),
		Steps: []resource.TestStep{
			{Config: made},
			{
				Config: made + fmt.Sprintf(`
data "plex_collection" "found" {
  library_id = %q
  title      = "TF-ACC lookup"
}

data "plex_playlist" "found" {
  title = "TF-ACC lookup"
}
`, lib),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.plex_collection.found", "id", "plex_collection.made", "id"),
					resource.TestCheckResourceAttr("data.plex_collection.found", "smart", "false"),
					resource.TestCheckResourceAttr("data.plex_collection.found", "summary", "found me"),
					resource.TestCheckResourceAttr("data.plex_collection.found", "items.#", "2"),
					resource.TestCheckResourceAttrPair("data.plex_playlist.found", "id", "plex_playlist.made", "id"),
					resource.TestCheckResourceAttr("data.plex_playlist.found", "type", "video"),
					resource.TestCheckResourceAttr("data.plex_playlist.found", "smart", "false"),
					resource.TestCheckResourceAttrPair("data.plex_playlist.found", "items.0", "plex_playlist.made", "items.0"),
					resource.TestCheckResourceAttrPair("data.plex_playlist.found", "items.1", "plex_playlist.made", "items.1"),
				),
			},
			{
				Config: made + fmt.Sprintf(`
data "plex_collection" "missing" {
  library_id = %q
  title      = "tf-acc No Such Thing"
}
`, lib),
				ExpectError: regexp.MustCompile(`No such collection`),
			},
			{
				Config:      made + `data "plex_playlist" "missing" { title = "tf-acc No Such Thing" }`,
				ExpectError: regexp.MustCompile(`No such playlist`),
			},
		},
	})
}
