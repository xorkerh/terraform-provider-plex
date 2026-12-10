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

// tagsAre checks one kind of tag on an item (ignoring case and order) and
// its lock. With wait it retries for up to 30 s, for after a refresh.
func tagsAre(key, field string, want []string, locked, wait bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		var last error
		for i := 0; i < 30; i++ {
			it, err := testAccClient().GetItem(context.Background(), key)
			if err != nil {
				return err
			}
			have := it.Tags(field)
			switch {
			case len(minus(want, have)) > 0 || len(minus(have, want)) > 0:
				last = fmt.Errorf("%s: have %q, want %q", field, have, want)
			case it.Locked(field) != locked:
				last = fmt.Errorf("%s: locked is %t, want %t", field, it.Locked(field), locked)
			default:
				return nil
			}
			if !wait {
				break
			}
			time.Sleep(time.Second)
		}
		return last
	}
}

// A show's genres: replace the agent's, change them (case only, a comma in
// a tag), repair drift, empty the list, import, and after an import give
// them back to the agent by unlocking and refreshing.
func TestAccItemTagsResource_show(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1")
	}
	testAccPreCheck(t)
	key := testAccShow(t)
	orig, err := testAccClient().GetItem(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	if orig.Locked("genre") || len(orig.Tags("genre")) == 0 {
		t.Fatalf("show %s should have its agent's genres, unlocked, to start with", key)
	}
	agent := orig.Tags("genre")
	cfg := func(body string) string {
		return fmt.Sprintf(`
resource "plex_item_tags" "test" {
  item_id = %q
%s
}
`, key, body)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             tagsAre(key, "genre", agent, false, true),
		Steps: []resource.TestStep{
			{
				Config:      cfg(`  moods = ["Eerie"]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`A show has no moods here`),
			},
			{
				Config: cfg(`  genres = ["Noir", "Sci-Fi & Fantasy", "Weird, Wonderful"]`),
				Check:  tagsAre(key, "genre", []string{"Noir", "Sci-Fi & Fantasy", "Weird, Wonderful"}, true, false),
			},
			{
				// Plex keeps "Noir"; the state keeps "noir", with no diff.
				Config: cfg(`  genres = ["noir"]`),
				Check: resource.ComposeTestCheckFunc(
					tagsAre(key, "genre", []string{"Noir"}, true, false),
					resource.TestCheckTypeSetElemAttr("plex_item_tags.test", "genres.*", "noir"),
				),
			},
			{
				PreConfig: func() {
					c := testAccClient()
					it, err := c.GetItem(context.Background(), key)
					if err == nil {
						err = c.SetTags(context.Background(), it, map[string][]string{"genre": {"Drama"}}, nil, nil)
					}
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg(`  genres = ["noir"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("plex_item_tags.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: tagsAre(key, "genre", []string{"Noir"}, true, false),
			},
			{
				Config: cfg(`  genres = []`),
				Check:  tagsAre(key, "genre", nil, true, false),
			},
			{
				ResourceName:      "plex_item_tags.test",
				ImportState:       true,
				ImportStateId:     key,
				ImportStateVerify: true,
			},
			{
				Config: `
removed {
  from = plex_item_tags.test
  lifecycle { destroy = false }
}
`,
			},
			{
				Config:             cfg(`  genres = []`),
				ResourceName:       "plex_item_tags.test",
				ImportState:        true,
				ImportStateId:      key,
				ImportStatePersist: true,
			},
			// Destroying now unlocks and refreshes: CheckDestroy waits for
			// the agent's genres.
		},
	})
}

// A movie with no agent: directors and writers come back exactly as they
// were (none, unlocked), since a refresh wouldn't fill them in.
func TestAccItemTagsResource_movie(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1")
	}
	testAccPreCheck(t)
	it := testAccLabelItem(t)
	for _, f := range []string{"director", "writer"} {
		if len(it.Tags(f)) > 0 || it.Locked(f) {
			t.Fatalf("item %s should start with no %ss, unlocked", it.RatingKey, f)
		}
	}
	cfg := func(body string) string {
		return fmt.Sprintf("resource \"plex_item_tags\" \"test\" {\n  item_id = %q\n%s\n}\n", it.RatingKey, body)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			tagsAre(it.RatingKey, "director", nil, false, false),
			tagsAre(it.RatingKey, "writer", nil, false, false),
		),
		Steps: []resource.TestStep{
			{
				Config: cfg(`  directors = ["Tfacc Director"]` + "\n" + `  writers = ["Tfacc Writer", "Tfacc Other"]`),
				Check: resource.ComposeTestCheckFunc(
					tagsAre(it.RatingKey, "director", []string{"Tfacc Director"}, true, false),
					tagsAre(it.RatingKey, "writer", []string{"Tfacc Writer", "Tfacc Other"}, true, false),
				),
			},
			{
				// Dropping writers gives them back: none, unlocked.
				Config: cfg(`  directors = ["Tfacc Director"]`),
				Check:  tagsAre(it.RatingKey, "writer", nil, false, false),
			},
		},
	})
}

func TestItemTagsResource_invalid(t *testing.T) {
	for name, tc := range map[string]struct{ body, err string }{
		"nothing":   {``, `Give at least one of`},
		"duplicate": {`genres = ["Noir", "noir"]`, `same tag to Plex`},
		"blank":     {`moods = [" "]`, `can't be blank`},
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      "provider \"plex\" {\n  url   = \"http://unused.invalid:32400\"\n  token = \"x\"\n}\n" + fmt.Sprintf("resource \"plex_item_tags\" \"t\" {\n  item_id = \"1\"\n  %s\n}\n", tc.body),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.err),
				}},
			})
		})
	}
}
