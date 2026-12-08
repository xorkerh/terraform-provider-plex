// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Needs at least one library on the test server.
func TestAccLibrariesDataSource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "plex_libraries" "all" {}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.plex_libraries.all", "id", "libraries"),
				resource.TestCheckResourceAttrSet("data.plex_libraries.all", "libraries.0.key"),
				resource.TestCheckResourceAttrSet("data.plex_libraries.all", "libraries.0.title"),
				resource.TestCheckResourceAttrSet("data.plex_libraries.all", "libraries.0.locations.0"),
			),
		}},
	})
}
