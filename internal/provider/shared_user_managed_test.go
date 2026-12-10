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

// Sharing with a managed user needs a server owned by the account whose
// Home the user is in. Like the managed-user test, it runs only against a
// THROWAWAY account: PLEX_HOME_TEST=1, PLEX_HOME_TOKEN, and PLEX_HOME_URL
// for a test server that account owns, with a library whose id is 1 and
// at least one other library.
func TestAccSharedUserResource_managed(t *testing.T) {
	tok, srv := os.Getenv("PLEX_HOME_TOKEN"), os.Getenv("PLEX_HOME_URL")
	if os.Getenv("PLEX_HOME_TEST") != "1" || tok == "" || srv == "" {
		t.Skip("set PLEX_HOME_TEST=1, PLEX_HOME_TOKEN (a throwaway account) and PLEX_HOME_URL (a server it owns) to run")
	}
	cfg := func(share string) string {
		return fmt.Sprintf(`
provider "plex" {
  url   = %q
  token = %q
}

resource "plex_managed_user" "kid" {
  name = "tf-acc share kid"
}

resource "plex_shared_user" "kid" {
  managed_user_id = plex_managed_user.kid.id
%s
}

data "plex_shared_users" "all" {
  depends_on = [plex_shared_user.kid]
}
`, srv, tok, share)
	}
	const addr = "plex_shared_user.kid"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccManagedShareGone(srv, tok),
		Steps: []resource.TestStep{
			{
				Config: cfg(`  library_ids = ["1"]
  allow_sync  = false
  movie_filter = { excluded_labels = ["scary"] }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(addr, "managed_user_id", "plex_managed_user.kid", "id"),
					resource.TestCheckNoResourceAttr(addr, "username"),
					resource.TestCheckResourceAttr(addr, "accepted", "true"),
					resource.TestCheckResourceAttr(addr, "library_ids.#", "1"),
					resource.TestCheckResourceAttr(addr, "movie_filter.excluded_labels.0", "scary"),
					resource.TestCheckTypeSetElemAttrPair("data.plex_shared_users.all", "shares.*.managed_user_id",
						"plex_managed_user.kid", "id"),
				),
			},
			// Libraries and sync change in place.
			{
				Config: cfg(`  all_libraries = true
  allow_sync    = true
  movie_filter  = { excluded_labels = ["scary"] }`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "all_libraries", "true"),
					resource.TestCheckNoResourceAttr(addr, "library_ids"),
					resource.TestCheckResourceAttr(addr, "allow_sync", "true"),
				),
			},
			// A filter change replaces the share, and the new one has it.
			{
				Config: cfg(`  all_libraries = true
  allow_sync    = true
  movie_filter  = { allowed_ratings = ["G"] }`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionDestroyBeforeCreate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "movie_filter.allowed_ratings.0", "G"),
					resource.TestCheckResourceAttr(addr, "movie_filter.excluded_labels.#", "0"),
					resource.TestCheckResourceAttr(addr, "allow_sync", "true"),
				),
			},
			// And that's stable.
			{
				Config: cfg(`  all_libraries = true
  allow_sync    = true
  movie_filter  = { allowed_ratings = ["G"] }`),
				PlanOnly: true,
			},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
		},
	})
}

// testAccManagedShareGone: destroying removes the share from the server.
func testAccManagedShareGone(srv, tok string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		c := plexapi.New(srv, tok, "test")
		ctx := context.Background()
		server, err := c.GetServer(ctx)
		if err != nil {
			return err
		}
		shares, err := c.ListShares(ctx, server.MachineIdentifier)
		if err != nil {
			return err
		}
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "plex_shared_user" {
				continue
			}
			for _, sh := range shares {
				if fmt.Sprint(sh.ID) == rs.Primary.ID {
					return fmt.Errorf("share %s still there after destroy", rs.Primary.ID)
				}
			}
		}
		return nil
	}
}

func TestSharedUserResource_whoInvalid(t *testing.T) {
	for name, tc := range map[string]struct{ body, err string }{
		"both":    {`username = "someone"` + "\n  managed_user_id = \"5\"", "Choose who to share with"},
		"neither": {``, "Who to share with"},
		"bad id":  {`managed_user_id = "kid"`, "Bad managed user id"},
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

resource "plex_shared_user" "x" {
  %s
  all_libraries = true
}
`, tc.body),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.err),
				}},
			})
		})
	}
}
