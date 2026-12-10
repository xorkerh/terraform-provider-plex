// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// hubState is what Plex shows: "id:RHS" per row in order, R/H/S for each
// switch that's on and - for off, e.g. "video.recent:RH-".
func hubState(lib string) (string, error) {
	hubs, err := testAccClient().Hubs(context.Background(), lib)
	if err != nil {
		return "", err
	}
	var out []string
	for _, h := range hubs {
		f := []byte("---")
		if h.Recommended {
			f[0] = 'R'
		}
		if h.OwnHome {
			f[1] = 'H'
		}
		if h.SharedHome {
			f[2] = 'S'
		}
		id := h.Identifier
		if plexapi.HubCollection(id) != "" {
			id = "collection"
		}
		out = append(out, id+":"+string(f))
	}
	return strings.Join(out, " "), nil
}

func hubsAre(lib, want string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		got, err := hubState(lib)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("rows:\n got  %s\n want %s", got, want)
		}
		return nil
	}
}

// Rows on blue's library 1 (a movie library of "other videos": its built-in
// rows are video.*): show, hide, order, collection rows, drift, import,
// and the reset on destroy.
func TestAccLibraryHubsResource(t *testing.T) {
	lib := testAccItemsLibrary()
	r := "plex_library_hubs.test"
	var defaults string
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			if err := testAccClient().ResetHubs(context.Background(), lib); err != nil {
				t.Fatal(err)
			}
			var err error
			if defaults, err = hubState(lib); err != nil {
				t.Fatal(err)
			}
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			return hubsAre(lib, defaults)(nil)
		},
		Steps: []resource.TestStep{
			{Config: testAccHubsConfig(lib, `
    { collection_id = plex_collection.row.id, home = true },
    { id = "video.recent", home = true, shared_home = true },
    { id = "video.unwatched.random" },`),
				Check: resource.ComposeAggregateTestCheckFunc(
					hubsAre(lib, "video.inprogress:--- collection:RH- video.recent:RHS video.unwatched.random:R-- recent.library.playlists:--- video.recentlyviewed:---"),
					resource.TestCheckResourceAttr(r, "rows.#", "3"),
					resource.TestCheckResourceAttrPair(r, "rows.0.collection_id", "plex_collection.row", "id"),
					resource.TestCheckNoResourceAttr(r, "rows.0.id"),
					resource.TestCheckResourceAttr(r, "rows.2.recommended", "true"),
					resource.TestCheckResourceAttr(r, "rows.2.home", "false"),
				)},
			// Reorder, keep Continue Watching, drop the collection's row.
			{Config: testAccHubsConfig(lib, `
    { id = "video.inprogress", home = true },
    { id = "video.unwatched.random", recommended = false, home = true },
    { id = "video.recent" },`),
				Check: hubsAre(lib, "video.inprogress:RH- video.unwatched.random:-H- video.recent:R-- recent.library.playlists:--- video.recentlyviewed:---")},
			// Someone turns a hidden row on in Plex: the plan shows it.
			{
				PreConfig: func() {
					if err := testAccClient().SetHub(context.Background(), lib, plexapi.Hub{Identifier: "video.recentlyviewed", Recommended: true}); err != nil {
						t.Fatal(err)
					}
				},
				Config: testAccHubsConfig(lib, `
    { id = "video.inprogress", home = true },
    { id = "video.unwatched.random", recommended = false, home = true },
    { id = "video.recent" },`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{Config: testAccHubsConfig(lib, `
    { id = "video.inprogress", home = true },
    { id = "video.unwatched.random", recommended = false, home = true },
    { id = "video.recent" },`),
				Check: hubsAre(lib, "video.inprogress:RH- video.unwatched.random:-H- video.recent:R-- recent.library.playlists:--- video.recentlyviewed:---")},
			{ResourceName: r, ImportState: true, ImportStateVerify: true},
			{Config: testAccHubsConfig(lib, `{ id = "video.recent", collection_id = plex_collection.row.id },`),
				ExpectError: regexp.MustCompile(`Choose one`)},
			{Config: testAccHubsConfig(lib, `{ id = "video.recent" }, { id = "video.inprogress" },`),
				ExpectError: regexp.MustCompile(`Continue Watching comes first`)},
			{Config: testAccHubsConfig(lib, `{ id = "video.recent" }, { id = "video.recent" },`),
				ExpectError: regexp.MustCompile(`Row listed twice`)},
			{Config: testAccHubsConfig(lib, `{ id = "custom.collection.1.5" },`),
				ExpectError: regexp.MustCompile(`Use collection_id`)},
			{Config: testAccHubsConfig(lib, `{ id = "video.nosuchrow" },`),
				ExpectError: regexp.MustCompile(`has no row "video.nosuchrow"`)},
		},
	})
}

func TestAccLibraryHubsDataSource(t *testing.T) {
	lib := testAccItemsLibrary()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`data "plex_library_hubs" "test" { library_id = %q }`, lib),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckTypeSetElemNestedAttrs("data.plex_library_hubs.test", "rows.*", map[string]string{"id": "video.recent"}),
				resource.TestCheckResourceAttrSet("data.plex_library_hubs.test", "rows.0.title"),
			),
		}},
	})
}

func testAccHubsConfig(lib, rows string) string {
	return fmt.Sprintf(`
data "plex_library_items" "test" { library_id = %[1]q }

resource "plex_collection" "row" {
  library_id = %[1]q
  title      = "tf-acc Row"
  items      = [data.plex_library_items.test.items[0].id]
}

resource "plex_library_hubs" "test" {
  library_id = %[1]q
  rows = [%[2]s
  ]
}
`, lib, rows)
}
