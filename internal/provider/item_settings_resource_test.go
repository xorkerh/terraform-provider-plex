// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// testAccShow finds a show that's matched to an agent (only those offer a
// choice of showOrdering), in any TV library. Blue has The Twilight Zone
// in "Rehearse TV" for this: two dummy episodes the Plex agent matched.
func testAccShow(t *testing.T) string {
	ctx := context.Background()
	c := testAccClient()
	libs, err := c.ListLibraries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range libs {
		if l.Type != "show" {
			continue
		}
		items, err := c.ListItems(ctx, l.Key)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			prefs, err := c.ListItemPrefs(ctx, it.RatingKey)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range prefs {
				if p.ID == "showOrdering" && len(p.Choices()) > 2 {
					return it.RatingKey
				}
			}
		}
	}
	t.Skip("no matched show on this server: add one to a TV library (any real show's name works)")
	return ""
}

func readItemSettings(key string) (map[string]string, error) {
	prefs, err := testAccClient().ListItemPrefs(context.Background(), key)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, p := range prefs {
		out[p.ID] = p.ValueString()
	}
	return out, nil
}

// itemSettingsAre checks the item's settings in Plex.
func itemSettingsAre(key string, want map[string]string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		got, err := readItemSettings(key)
		if err != nil {
			return err
		}
		for k, v := range want {
			if got[k] != v {
				return fmt.Errorf("%s is %q, want %q", k, got[k], v)
			}
		}
		return nil
	}
}

// Set, change, give back one setting, repair drift, import, reject bad
// names and values; destroying puts back what the show had.
func TestAccItemSettingsResource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1")
	}
	testAccPreCheck(t)
	key := testAccShow(t)
	orig, err := readItemSettings(key)
	if err != nil {
		t.Fatal(err)
	}
	// Two orderings the show isn't using now.
	var order []string
	for _, o := range []string{"tmdbAiring", "tvdbAiring", "tvdbAbsolute"} {
		if o != orig["showOrdering"] {
			order = append(order, o)
		}
	}
	sortNew := map[bool]string{true: "0", false: "1"}[orig["episodeSort"] == "1"]
	flatNew := map[bool]string{true: "0", false: "1"}[orig["flattenSeasons"] == "1"]
	flatOther := map[bool]string{true: "-1", false: "1"}[flatNew == "1"]

	cfg := func(body string) string {
		return fmt.Sprintf(`
resource "plex_item_settings" "test" {
  item_id  = %q
  settings = {
%s
  }
}
`, key, body)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: itemSettingsAre(key, map[string]string{
			"showOrdering": orig["showOrdering"], "episodeSort": orig["episodeSort"], "flattenSeasons": orig["flattenSeasons"],
		}),
		Steps: []resource.TestStep{
			{
				Config:      cfg(`    showOrdering = "nonsense"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`showOrdering must be one of these`),
			},
			{
				Config:      cfg(`    showordering = "tmdbAiring"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Did you mean "showOrdering"`),
			},
			{
				Config: cfg(fmt.Sprintf("    showOrdering = %q\n    episodeSort = %q", order[0], sortNew)),
				Check: resource.ComposeTestCheckFunc(
					itemSettingsAre(key, map[string]string{"showOrdering": order[0], "episodeSort": sortNew}),
					resource.TestCheckResourceAttr("plex_item_settings.test", "id", key),
				),
			},
			{
				// Drop episodeSort (goes back), change the order, add one.
				Config: cfg(fmt.Sprintf("    showOrdering = %q\n    flattenSeasons = %q", order[1], flatNew)),
				Check: itemSettingsAre(key, map[string]string{
					"showOrdering": order[1], "episodeSort": orig["episodeSort"], "flattenSeasons": flatNew,
				}),
			},
			{
				// Someone changes it in the Plex web app: the plan puts it back.
				PreConfig: func() {
					err := testAccClient().SetItemPrefs(context.Background(), key, map[string]string{"flattenSeasons": flatOther})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg(fmt.Sprintf("    showOrdering = %q\n    flattenSeasons = %q", order[1], flatNew)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("plex_item_settings.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: itemSettingsAre(key, map[string]string{"flattenSeasons": flatNew}),
			},
			{
				ResourceName:                         "plex_item_settings.test",
				ImportState:                          true,
				ImportStateId:                        key + ":showOrdering,flattenSeasons",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "item_id",
			},
		},
	})
}

// Letting go of a setting restores the saved value, or Plex's default
// when there's none (after an import).
func TestItemSettings_givenBack(t *testing.T) {
	p := plexapi.Pref{ID: "episodeSort", Default: "-1"}
	if got := givenBack(p, map[string]string{"episodeSort": "1"}); got != "1" {
		t.Errorf("with a saved value: got %q", got)
	}
	if got := givenBack(p, map[string]string{}); got != "-1" {
		t.Errorf("after an import: got %q, want the default", got)
	}
}
