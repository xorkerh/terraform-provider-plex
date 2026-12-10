// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

func testAccClient() *plexapi.Client {
	return plexapi.New(os.Getenv("PLEX_URL"), os.Getenv("PLEX_TOKEN"), "test")
}

// testAccLabelItem is the first item in the test library, found the same
// way the config finds it.
func testAccLabelItem(t *testing.T) *plexapi.ItemDetail {
	ctx := context.Background()
	c := testAccClient()
	items, err := c.ListItems(ctx, testAccItemsLibrary())
	if err != nil || len(items) == 0 {
		t.Fatalf("listing test library: %v (%d items)", err, len(items))
	}
	it, err := c.GetItem(ctx, items[0].RatingKey)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

// hasLabels checks the item's labels in Plex, ignoring case.
func hasLabels(t *testing.T, want, notWant []string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		it := testAccLabelItem(t)
		got := strings.ToLower(strings.Join(it.Labels(), "|"))
		have := strings.Split(got, "|")
		for _, w := range want {
			if !slices.Contains(have, strings.ToLower(w)) {
				return fmt.Errorf("label %q missing; item has %q", w, it.Labels())
			}
		}
		for _, w := range notWant {
			if slices.Contains(have, strings.ToLower(w)) {
				return fmt.Errorf("label %q still there; item has %q", w, it.Labels())
			}
		}
		return nil
	}
}

// Look an item up by title, label it, change the labels (including a
// case-only change and a hand-added label that must survive), catch drift,
// import, and destroy.
func TestAccItemLabelsResource(t *testing.T) {
	lib := testAccItemsLibrary()
	ctx := context.Background()
	cfg := func(labels string) string {
		return fmt.Sprintf(`
data "plex_library_items" "lib" { library_id = %[1]q }

data "plex_item" "first" {
  library_id = %[1]q
  title      = data.plex_library_items.lib.items[0].title
}

resource "plex_item_labels" "test" {
  item_id = data.plex_item.first.id
  labels  = %[2]s
}
`, lib, labels)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := hasLabels(t, []string{"tf-acc hand"}, []string{"tf-acc kids", "tf-acc new", "tf-acc a,b"})(s); err != nil {
				return err
			}
			it := testAccLabelItem(t)
			return testAccClient().RemoveLabels(ctx, it, []string{"tf-acc hand"})
		},
		Steps: []resource.TestStep{
			{
				Config: cfg(`["tf-acc kids", "tf-acc a,b"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.plex_item.first", "id", "data.plex_library_items.lib", "items.0.id"),
					resource.TestCheckResourceAttrPair("plex_item_labels.test", "item_id", "data.plex_item.first", "id"),
					resource.TestCheckResourceAttr("plex_item_labels.test", "labels.#", "2"),
					hasLabels(t, []string{"tf-acc kids", "tf-acc a,b"}, nil),
				),
			},
			{
				// Someone adds a label by hand; then the config renames one
				// label's case, drops the comma one and adds another.
				PreConfig: func() {
					if err := testAccClient().AddLabels(ctx, testAccLabelItem(t), []string{"tf-acc hand"}); err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg(`["TF-ACC Kids", "tf-acc new"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckTypeSetElemAttr("plex_item_labels.test", "labels.*", "TF-ACC Kids"),
					hasLabels(t, []string{"tf-acc kids", "tf-acc new", "tf-acc hand"}, []string{"tf-acc a,b"}),
				),
			},
			{
				// A label removed in the Plex web app shows up as a change.
				PreConfig: func() {
					if err := testAccClient().RemoveLabels(ctx, testAccLabelItem(t), []string{"tf-acc new"}); err != nil {
						t.Fatal(err)
					}
				},
				Config:             cfg(`["TF-ACC Kids", "tf-acc new"]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: cfg(`["TF-ACC Kids", "tf-acc new"]`),
				Check:  hasLabels(t, []string{"tf-acc new"}, nil),
			},
			{
				// Import adopts every label the item has, the hand one too.
				ResourceName: "plex_item_labels.test",
				ImportState:  true,
				ImportStateCheck: func(s []*terraform.InstanceState) error {
					if n := s[0].Attributes["labels.#"]; n != "3" {
						return fmt.Errorf("imported %s labels, want 3: %v", n, s[0].Attributes)
					}
					return nil
				},
			},
		},
	})
}

func TestItemLookupAndLabels_invalid(t *testing.T) {
	for name, tc := range map[string]struct{ cfg, err string }{
		"no labels":  {`resource "plex_item_labels" "x" {` + "\n" + `item_id = "1"` + "\n" + `labels = []` + "\n}", "No labels"},
		"blank":      {`resource "plex_item_labels" "x" {` + "\n" + `item_id = "1"` + "\n" + `labels = [" "]` + "\n}", "Blank label"},
		"case twins": {`resource "plex_item_labels" "x" {` + "\n" + `item_id = "1"` + "\n" + `labels = ["kids", "Kids"]` + "\n}", "same label"},
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: tc.cfg, PlanOnly: true, ExpectError: regexp.MustCompile(tc.err)}},
			})
		})
	}
}

func TestAccItemDataSource_noMatch(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
data "plex_item" "x" {
  library_id = %q
  title      = "tf-acc no such title"
}
`, testAccItemsLibrary()),
			ExpectError: regexp.MustCompile("No such item"),
		}},
	})
}
