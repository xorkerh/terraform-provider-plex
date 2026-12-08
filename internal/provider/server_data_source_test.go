// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccServerDataSource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "plex_server" "this" {}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet("data.plex_server.this", "machine_identifier"),
				resource.TestCheckResourceAttrSet("data.plex_server.this", "version"),
				resource.TestCheckResourceAttrPair("data.plex_server.this", "id", "data.plex_server.this", "machine_identifier"),
			),
		}},
	})
}
