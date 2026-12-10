// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// metaIs checks fields on an item in Plex: each wanted field must have
// that value and be locked, and each field in unlocked must not be. (It
// goes by rating key: renaming the item changes where it sorts.)
func metaIs(key string, want map[string]string, unlocked ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		it, err := testAccClient().GetItem(context.Background(), key)
		if err != nil {
			return err
		}
		for name, v := range want {
			if got := it.FieldValue(name); got != v {
				return fmt.Errorf("%s is %q, want %q", name, got, v)
			}
			if !it.Locked(name) {
				return fmt.Errorf("%s isn't locked", name)
			}
		}
		for _, name := range unlocked {
			if it.Locked(name) {
				return fmt.Errorf("%s is still locked", name)
			}
		}
		return nil
	}
}

func TestAccItemMetadataResource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1")
	}
	testAccPreCheck(t)
	orig := testAccLabelItem(t)
	for _, f := range metaFields {
		if orig.Locked(f.plex) {
			t.Fatalf("the test item already has %s locked; unlock it in Plex first (this test gives it back to Plex at the end)", f.plex)
		}
	}
	cfg := func(body string) string {
		return fmt.Sprintf(`
resource "plex_item_metadata" "test" {
  item_id = %q
%s
}
`, orig.RatingKey, body)
	}
	all := []string{"title", "titleSort", "summary", "originallyAvailableAt", "year"}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		// Removing the resource unlocks its fields and refreshes the item,
		// which Plex does in the background: wait for the old title.
		CheckDestroy: func(s *terraform.State) error {
			var err error
			for i := 0; i < 30; i++ {
				err = metaIs(orig.RatingKey, nil, all...)(s)
				if err == nil {
					it, gerr := testAccClient().GetItem(context.Background(), orig.RatingKey)
					switch {
					case gerr != nil:
						err = gerr
					case it.Title != orig.Title:
						err = fmt.Errorf("title is %q, want Plex's %q back", it.Title, orig.Title)
					}
				}
				if err == nil {
					return nil
				}
				time.Sleep(time.Second)
			}
			return err
		},
		Steps: []resource.TestStep{
			{
				Config: cfg(`
  title        = "tf-acc title"
  sort_title   = "tf-acc sort"
  summary      = "line one\nline two"
  release_date = "1999-12-31"
  year         = 1999
`),
				Check: metaIs(orig.RatingKey, map[string]string{
					"title": "tf-acc title", "titleSort": "tf-acc sort", "summary": "line one\nline two",
					"originallyAvailableAt": "1999-12-31", "year": "1999",
				}),
			},
			{
				// Change one field, clear one, and give three back to Plex.
				Config: cfg(`
  title      = "tf-acc title 2"
  sort_title = ""
`),
				Check: metaIs(orig.RatingKey, map[string]string{"title": "tf-acc title 2", "titleSort": ""},
					"summary", "originallyAvailableAt", "year"),
			},
			{
				// Someone unlocks the title in Plex: the next apply locks it again.
				PreConfig: func() {
					c := testAccClient()
					it, err := c.GetItem(context.Background(), orig.RatingKey)
					if err == nil {
						err = c.SetFields(context.Background(), it, nil, []string{"title"})
					}
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg(`
  title      = "tf-acc title 2"
  sort_title = ""
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("plex_item_metadata.test", plancheck.ResourceActionUpdate)},
				},
				Check: metaIs(orig.RatingKey, map[string]string{"title": "tf-acc title 2", "titleSort": ""}),
			},
			{
				ResourceName:      "plex_item_metadata.test",
				ImportState:       true,
				ImportStateId:     orig.RatingKey,
				ImportStateVerify: true,
			},
		},
	})
}

func TestItemMetadataResource_invalid(t *testing.T) {
	for name, tc := range map[string]struct{ body, err string }{
		"nothing":    {``, "No fields"},
		"blank":      {`title = " "`, "Blank title"},
		"bad date":   {`release_date = "12/31/1999"`, "Bad release date"},
		"no day":     {`release_date = "1999-02-30"`, "Bad release date"},
		"bad year":   {`year = 0`, "Bad year"},
		"empty date": {`release_date = ""`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			step := resource.TestStep{
				Config: fmt.Sprintf(`
provider "plex" {
  url   = "http://unused.invalid:32400"
  token = "x"
}

resource "plex_item_metadata" "x" {
  item_id = "1"
  %s
}
`, tc.body),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			}
			if tc.err != "" {
				step.ExpectError = regexp.MustCompile(tc.err)
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{step},
			})
		})
	}
}
