// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Importing something that isn't there must say so plainly, never import an
// empty shell that the next apply would "create". Server-side resources
// only, so it needs nothing from plex.tv.
func TestAccImport_missing(t *testing.T) {
	ids := map[string]string{
		"plex_collection":    "999999",
		"plex_item_art":      "999999",
		"plex_item_labels":   "999999",
		"plex_item_metadata": "999999",
		"plex_item_settings": "999999:showOrdering",
		"plex_item_tags":     "999999",
		"plex_library":       "999",
		"plex_library_hubs":  "999",
		"plex_playlist":      "999999",
	}
	for typ, id := range ids {
		t.Run(typ, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:        `resource "` + typ + `" "x" {}`,
					ResourceName:  typ + ".x",
					ImportState:   true,
					ImportStateId: id,
					ExpectError:   regexp.MustCompile(`Cannot import non-existent remote object|No such item`),
				}},
			})
		})
	}
}
