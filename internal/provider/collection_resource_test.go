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

// testAccItemsLibrary is a movie library on plex-blue with at least two
// items. Blue's library 1 ("Test") holds two YouTube videos for this.
func testAccItemsLibrary() string {
	if s := os.Getenv("PLEX_TEST_SECTION"); s != "" {
		return s
	}
	return "1"
}

// Regular and smart collections: create, edit, switch kind, import, destroy.
func TestAccCollectionResource(t *testing.T) {
	lib := testAccItemsLibrary()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCollectionDestroyed,
		Steps: []resource.TestStep{
			// 1. Regular with the first item, smart with a filter.
			{
				Config: testAccCollectionConfig(lib, "tf-acc Regular", "", "[local.ids[0]]", `"year>>=1900"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_collection.regular", "title", "tf-acc Regular"),
					resource.TestCheckResourceAttr("plex_collection.regular", "items.#", "1"),
					resource.TestCheckResourceAttr("plex_collection.smart", "filter", "year>>=1900"),
					resource.TestCheckNoResourceAttr("plex_collection.smart", "items"),
				),
			},
			// 2. Rename, add a summary, add the second item, change the filter.
			{
				Config: testAccCollectionConfig(lib, "tf-acc Renamed", "hello", "local.ids", `"year>>=2000"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_collection.regular", "title", "tf-acc Renamed"),
					resource.TestCheckResourceAttr("plex_collection.regular", "summary", "hello"),
					resource.TestCheckResourceAttr("plex_collection.regular", "items.#", "2"),
					resource.TestCheckResourceAttr("plex_collection.smart", "filter", "year>>=2000"),
				),
			},
			// 3. Import both and check every attribute matches.
			{ResourceName: "plex_collection.regular", ImportState: true, ImportStateVerify: true},
			{ResourceName: "plex_collection.smart", ImportState: true, ImportStateVerify: true},
		},
	})
}

func testAccCollectionConfig(lib, title, summary, items, filter string) string {
	return fmt.Sprintf(`
data "plex_library_items" "test" { library_id = %[1]q }

locals {
  ids = slice([for i in data.plex_library_items.test.items : i.id], 0, 2)
}

resource "plex_collection" "regular" {
  library_id = %[1]q
  title      = %[2]q
  summary    = %[3]q
  items      = %[4]s
}

resource "plex_collection" "smart" {
  library_id = %[1]q
  title      = "tf-acc Smart"
  filter     = %[5]s
}
`, lib, title, summary, items, filter)
}

// After destroy, every collection the test made must be gone from Plex.
func testAccCollectionDestroyed(s *terraform.State) error {
	c := plexapi.New(os.Getenv("PLEX_URL"), os.Getenv("PLEX_TOKEN"), "test")
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "plex_collection" {
			continue
		}
		_, err := c.GetCollection(context.Background(), rs.Primary.ID)
		if err == nil {
			return fmt.Errorf("collection %s still exists after destroy", rs.Primary.ID)
		}
		if !errors.Is(err, plexapi.ErrNotFound) {
			return err
		}
	}
	return nil
}
