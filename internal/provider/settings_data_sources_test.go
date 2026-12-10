// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Every real setting, choices and all, converts: a real server's
// choice lists are messier than the fake's.
func TestAccSettingsDataSources(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
data "plex_server_settings" "all" {}
data "plex_library_settings" "lib" { library_id = %q }

output "server_choices" {
  value = length([for s in data.plex_server_settings.all.settings : s if length(s.choices) > 0])
}
`, testAccItemsLibrary()),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet("data.plex_server_settings.all", "settings.#"),
				resource.TestCheckResourceAttrSet("data.plex_library_settings.lib", "settings.#"),
				resource.TestCheckTypeSetElemNestedAttrs("data.plex_library_settings.lib", "settings.*", map[string]string{"name": "hidden", "choices.%": "3"}),
			),
		}},
	})
}
