// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// Runs against plex-blue only: creates a library, renames it and adds a
// folder, imports it, then destroys it and checks Plex really deleted it.
func TestAccLibraryResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccLibraryDestroyed,
		Steps: []resource.TestStep{
			// 1. Create, leaving agent/scanner/language to the defaults.
			{
				Config: testAccLibraryConfig("tf-acc Movies", `"/media/scratchlib"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_library.test", "name", "tf-acc Movies"),
					resource.TestCheckResourceAttr("plex_library.test", "agent", "tv.plex.agents.movie"),
					resource.TestCheckResourceAttr("plex_library.test", "scanner", "Plex Movie"),
					resource.TestCheckResourceAttr("plex_library.test", "language", "en-US"),
					resource.TestCheckResourceAttr("plex_library.test", "locations.#", "1"),
					resource.TestCheckResourceAttrSet("plex_library.test", "id"),
					resource.TestCheckResourceAttrSet("plex_library.test", "uuid"),
				),
			},
			// 2. Rename and add a folder, listed in the "wrong" order on purpose:
			//    Plex sorts them, and the set means that's not a diff.
			{
				Config: testAccLibraryConfig("tf-acc Renamed", `"/media/scratchlib", "/media/scratch2"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_library.test", "name", "tf-acc Renamed"),
					resource.TestCheckResourceAttr("plex_library.test", "locations.#", "2"),
					resource.TestCheckTypeSetElemAttr("plex_library.test", "locations.*", "/media/scratch2"),
				),
			},
			// 3. Import by key and check every attribute matches.
			{
				ResourceName:      "plex_library.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccLibraryConfig(name, locations string) string {
	return fmt.Sprintf(`
resource "plex_library" "test" {
  name      = %q
  type      = "movie"
  locations = [%s]
}
`, name, locations)
}

// After destroy, every library the test made must be gone from Plex.
func testAccLibraryDestroyed(s *terraform.State) error {
	c := plexapi.New(os.Getenv("PLEX_URL"), os.Getenv("PLEX_TOKEN"), "test")
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "plex_library" {
			continue
		}
		_, err := c.GetLibrary(context.Background(), rs.Primary.ID)
		if err == nil {
			return fmt.Errorf("library %s still exists after destroy", rs.Primary.ID)
		}
		if !errors.Is(err, plexapi.ErrNotFound) {
			return err
		}
	}
	return nil
}
