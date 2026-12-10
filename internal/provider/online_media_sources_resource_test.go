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

// The settings belong to the plex.tv account, so this runs only against a
// THROWAWAY account (PLEX_HOME_TEST=1, PLEX_HOME_TOKEN, PLEX_HOME_URL).
// Destroying must leave every row as it found it.
func TestAccOnlineMediaSourcesResource(t *testing.T) {
	tok, srv := os.Getenv("PLEX_HOME_TOKEN"), os.Getenv("PLEX_HOME_URL")
	if os.Getenv("PLEX_HOME_TEST") != "1" || tok == "" || srv == "" {
		t.Skip("set PLEX_HOME_TEST=1, PLEX_HOME_TOKEN (a throwaway account) and PLEX_HOME_URL to run")
	}
	ctx := context.Background()
	c := plexapi.New(srv, tok, "test")
	stored, err := c.OptOuts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	start := current(stored)

	cfg := func(body string) string {
		return fmt.Sprintf(`
provider "plex" {
  url   = %q
  token = %q
}

resource "plex_online_media_sources" "this" {
%s
}
`, srv, tok, body)
	}
	const addr = "plex_online_media_sources.this"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			return onlineSourcesAre(c, start)
		},
		Steps: []resource.TestStep{
			{
				Config: cfg(`  live_tv          = "disabled"
  friends_activity = "disabled"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "account"),
					resource.TestCheckResourceAttr(addr, "live_tv", "disabled"),
					resource.TestCheckNoResourceAttr(addr, "movies_and_shows"),
					func(*terraform.State) error {
						return onlineSourcesAre(c, map[string]string{
							"tv.plex.provider.epg": plexapi.OptOut, "includeSocialProof": plexapi.OptOut,
						})
					},
				),
			},
			// Change one, let go of one (back to how it was), add one.
			{
				Config: cfg(`  live_tv                = "disabled_for_managed_accounts"
  streaming_availability = "disabled"`),
				Check: func(*terraform.State) error {
					return onlineSourcesAre(c, map[string]string{
						"tv.plex.provider.epg":  plexapi.OptOutManaged,
						"includeSocialProof":    start["includeSocialProof"],
						"includeAvailabilities": plexapi.OptOut,
					})
				},
			},
			// A change made in the web app shows up and is put right.
			{
				PreConfig: func() {
					if err := c.SetOptOut(ctx, "tv.plex.provider.epg", plexapi.OptIn); err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg(`  live_tv                = "disabled_for_managed_accounts"
  streaming_availability = "disabled"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
				}},
				Check: resource.TestCheckResourceAttr(addr, "live_tv", "disabled_for_managed_accounts"),
			},
			// An import takes over every row the account has changed, which
			// includes these two.
			{
				ResourceName: addr, ImportState: true, ImportStateId: "account",
				ImportStateCheck: func(is []*terraform.InstanceState) error {
					a := is[0].Attributes
					if a["live_tv"] != "disabled_for_managed_accounts" || a["streaming_availability"] != "disabled" {
						return fmt.Errorf("imported: %v", a)
					}
					return nil
				},
			},
		},
	})
}

// onlineSourcesAre checks the account's rows (key -> plex.tv value).
func onlineSourcesAre(c *plexapi.Client, want map[string]string) error {
	stored, err := c.OptOuts(context.Background())
	if err != nil {
		return err
	}
	now := current(stored)
	for k, v := range want {
		if now[k] != v {
			return fmt.Errorf("%s is %q, want %q", k, now[k], v)
		}
	}
	return nil
}

func TestOnlineMediaSourcesResource_invalid(t *testing.T) {
	for name, tc := range map[string]struct{ body, err string }{
		"nothing":       {``, "Nothing to manage"},
		"not a choice":  {`discover_source = "enabled"`, "Not a choice for this source"},
		"no managed":    {`friends_activity = "disabled_for_managed_accounts"`, "Not a choice for this source"},
		"made-up value": {`live_tv = "off"`, "Not a choice for this source"},
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config: fmt.Sprintf(`
provider "plex" {
  url   = "http://unused.invalid:32400"
  token = "x"
}

resource "plex_online_media_sources" "x" {
  %s
}
`, tc.body),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.err),
				}},
			})
		})
	}
}
