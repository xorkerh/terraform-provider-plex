// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"crypto/sha1" //nolint:gosec // matches Plex's poster ids
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
	poster := testPNG(t)
	extras := fmt.Sprintf("mode = \"hide_items\"\n  sort = \"alpha\"\n  poster = %q", poster)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCollectionDestroyed,
		Steps: []resource.TestStep{
			// 1. Regular with the first item, smart with a filter.
			{
				Config: testAccCollectionConfig(lib, "tf-acc Regular", "", "[local.ids[0]]", `"year>>=1900"`, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_collection.regular", "title", "tf-acc Regular"),
					resource.TestCheckResourceAttr("plex_collection.regular", "items.#", "1"),
					resource.TestCheckResourceAttr("plex_collection.smart", "filter", "year>>=1900"),
					resource.TestCheckNoResourceAttr("plex_collection.smart", "items"),
					resource.TestCheckResourceAttr("plex_collection.regular", "mode", "default"),
					resource.TestCheckResourceAttr("plex_collection.regular", "sort", "release"),
					resource.TestCheckNoResourceAttr("plex_collection.regular", "poster_sha1"),
				),
			},
			// 2. Rename, add a summary, add the second item, change the filter;
			// set mode, sort and a poster.
			{
				Config: testAccCollectionConfig(lib, "tf-acc Renamed", "hello", "local.ids", `"year>>=2000"`, extras),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_collection.regular", "title", "tf-acc Renamed"),
					resource.TestCheckResourceAttr("plex_collection.regular", "summary", "hello"),
					resource.TestCheckResourceAttr("plex_collection.regular", "items.#", "2"),
					resource.TestCheckResourceAttr("plex_collection.smart", "filter", "year>>=2000"),
					resource.TestCheckResourceAttr("plex_collection.regular", "mode", "hide_items"),
					resource.TestCheckResourceAttr("plex_collection.regular", "sort", "alpha"),
					resource.TestCheckResourceAttr("plex_collection.regular", "poster_sha1", testPNGSHA1),
					resource.TestCheckResourceAttr("plex_collection.smart", "mode", "hide_items"),
				),
			},
			// A misspelled filter field is refused: Plex itself would ignore it
			// and quietly match the whole library.
			{
				Config:      testAccCollectionConfig(lib, "tf-acc Renamed", "hello", "local.ids", `"yeer>>=2000"`, extras),
				ExpectError: regexp.MustCompile(`unknown filter field "yeer"`),
			},
			// 3. Import both and check every attribute matches.
			// poster is a local path: Plex only knows the image, not where it came from.
			{ResourceName: "plex_collection.regular", ImportState: true, ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"poster"}},
			{ResourceName: "plex_collection.smart", ImportState: true, ImportStateVerify: true},
		},
	})
}

func testAccCollectionConfig(lib, title, summary, items, filter, extras string) string {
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
  %[6]s
}

resource "plex_collection" "smart" {
  library_id = %[1]q
  title      = "tf-acc Smart"
  filter     = %[5]s
  mode       = %[7]q
}
`, lib, title, summary, items, filter, extras, smartMode(extras))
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

// smartMode gives the smart collection a mode only in the step with extras.
func smartMode(extras string) string {
	if extras == "" {
		return "default"
	}
	return "hide_items"
}

// testPNG is a tiny 1x1 red PNG; testPNGSHA1 is its hash, which is the id
// Plex gives it once uploaded.
const testPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC"

var testPNGSHA1 = func() string {
	b, _ := base64.StdEncoding.DecodeString(testPNGBase64)
	sum := sha1.Sum(b) //nolint:gosec // matches Plex's poster ids
	return hex.EncodeToString(sum[:])
}()

func testPNG(t *testing.T) string {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(testPNGBase64)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "poster.png")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// ordered_items: created in order, reordered, a hand reorder in Plex put
// back, then switched to items in place. Plus the config checks.
func TestAccCollectionResource_ordered(t *testing.T) {
	lib := testAccItemsLibrary()
	const r, d = "plex_collection.ordered", "data.plex_library_items.test"
	var id string
	saveID := resource.TestCheckResourceAttrWith(r, "id", func(v string) error { id = v; return nil })
	sameID := resource.TestCheckResourceAttrWith(r, "id", func(v string) error {
		if v != id {
			return fmt.Errorf("collection was replaced: id %s, was %s", v, id)
		}
		return nil
	})
	inOrder := func(first, second string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(r, "ordered_items.#", "2"),
			resource.TestCheckResourceAttrPair(r, "ordered_items.0", d, "items."+first+".id"),
			resource.TestCheckResourceAttrPair(r, "ordered_items.1", d, "items."+second+".id"),
			resource.TestCheckResourceAttr(r, "sort", "custom"),
		)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCollectionDestroyed,
		Steps: []resource.TestStep{
			{Config: testAccOrderedConfig(lib, "ordered_items = [local.ids[1], local.ids[0]]"),
				Check: resource.ComposeAggregateTestCheckFunc(inOrder("1", "0"), saveID)},
			{Config: testAccOrderedConfig(lib, "ordered_items = local.ids"),
				Check: resource.ComposeAggregateTestCheckFunc(inOrder("0", "1"), sameID)},
			// Someone drags them around in Plex: the apply puts them back.
			{
				PreConfig: func() {
					c := testAccClient()
					ids, err := c.CollectionItems(context.Background(), id)
					if err == nil && len(ids) == 2 {
						err = c.OrderCollection(context.Background(), id, []string{ids[1], ids[0]})
					}
					if err != nil {
						t.Fatal(err)
					}
				},
				Config:             testAccOrderedConfig(lib, "ordered_items = local.ids"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{Config: testAccOrderedConfig(lib, "ordered_items = local.ids"),
				Check: resource.ComposeAggregateTestCheckFunc(inOrder("0", "1"), sameID)},
			// Import reads a custom-sorted collection back as ordered_items.
			{ResourceName: r, ImportState: true, ImportStateVerify: true},
			// A smart collection may say sort = "release" (what Plex reports,
			// and what -generate-config-out writes), but nothing else.
			{Config: testAccOrderedConfig(lib, "ordered_items = local.ids") + testAccSmartSort("release"),
				PlanOnly: true, ExpectNonEmptyPlan: true},
			{Config: testAccOrderedConfig(lib, "ordered_items = local.ids") + testAccSmartSort("alpha"),
				PlanOnly: true, ExpectError: regexp.MustCompile(`Smart collections can't be sorted`)},
			{Config: testAccOrderedConfig(lib, "items = local.ids"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(r, "items.#", "2"),
					resource.TestCheckNoResourceAttr(r, "ordered_items.#"),
					resource.TestCheckResourceAttr(r, "sort", "release"),
					sameID)},
			{Config: testAccOrderedConfig(lib, "ordered_items = [local.ids[0], local.ids[0]]"),
				ExpectError: regexp.MustCompile(`Item listed twice`)},
			{Config: testAccOrderedConfig(lib, "ordered_items = local.ids\n  sort = \"alpha\""),
				ExpectError: regexp.MustCompile(`ordered_items needs custom sort`)},
			{Config: testAccOrderedConfig(lib, "ordered_items = local.ids\n  items = local.ids"),
				ExpectError: regexp.MustCompile(`Choose one`)},
		},
	})
}

func testAccOrderedConfig(lib, body string) string {
	return fmt.Sprintf(`
data "plex_library_items" "test" { library_id = %[1]q }

locals {
  ids = slice([for i in data.plex_library_items.test.items : i.id], 0, 2)
}

resource "plex_collection" "ordered" {
  library_id = %[1]q
  title      = "tf-acc Ordered"
  %[2]s
}
`, lib, body)
}

func testAccSmartSort(sort string) string {
	return fmt.Sprintf(`
resource "plex_collection" "smart_sorted" {
  library_id = "1"
  title      = "tf-acc Smart Sorted"
  filter     = "year>>=1900"
  sort       = %q
}
`, sort)
}
