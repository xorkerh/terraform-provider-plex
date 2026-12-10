// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Data sources give an empty list, not null, when there's nothing to list,
// so length() and for expressions work on a fresh server. plex-blue has no
// shares and no webhooks. Both come from plex.tv, which needs an account
// token: CI's token is the blue server's own, which plex.tv refuses (401).
func TestAccDataSources_emptyLists(t *testing.T) {
	if os.Getenv("PLEX_TV_TEST") != "1" {
		t.Skip("set PLEX_TV_TEST=1 to run; it needs a plex.tv account token")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "plex_shared_users" "s" {}
data "plex_webhooks" "w" {}
output "n" { value = length(data.plex_shared_users.s.shares) + length(data.plex_webhooks.w.urls) }
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.plex_shared_users.s", "shares.#", "0"),
				resource.TestCheckResourceAttr("data.plex_webhooks.w", "urls.#", "0"),
			),
		}},
	})
}
