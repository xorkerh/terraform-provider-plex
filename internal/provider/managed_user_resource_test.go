// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// Managed users live in a plex.tv account's Plex Home, and creating one
// turns Home on. So this runs only with PLEX_HOME_TEST=1 and PLEX_HOME_TOKEN
// set to a THROWAWAY account's token, never the owner's (and never in CI).
func TestAccManagedUserResource(t *testing.T) {
	tok := os.Getenv("PLEX_HOME_TOKEN")
	if os.Getenv("PLEX_HOME_TEST") != "1" || tok == "" {
		t.Skip("set PLEX_HOME_TEST=1 and PLEX_HOME_TOKEN (a throwaway account) to run")
	}
	cfg := func(body string) string {
		return fmt.Sprintf(`
provider "plex" {
  url   = "http://unused.invalid:32400"
  token = %q
}

resource "plex_managed_user" "test" {
%s
}

data "plex_home_users" "all" {
  depends_on = [plex_managed_user.test]
}
`, tok, body)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccManagedUserGone(tok),
		Steps: []resource.TestStep{
			{
				Config: cfg(`  name = "tf-acc kid"
  restriction_profile = "teen"
  pin = "1234"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_managed_user.test", "name", "tf-acc kid"),
					resource.TestCheckResourceAttr("plex_managed_user.test", "restriction_profile", "teen"),
					resource.TestCheckResourceAttr("plex_managed_user.test", "protected", "true"),
					resource.TestCheckResourceAttrSet("plex_managed_user.test", "uuid"),
					resource.TestCheckTypeSetElemNestedAttrs("data.plex_home_users.all", "users.*",
						map[string]string{"name": "tf-acc kid", "managed": "true", "restriction_profile": "teen"}),
				),
			},
			// Rename, change the profile, drop the PIN.
			{
				Config: cfg(`  name = "tf-acc renamed"
  restriction_profile = "little_kid"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_managed_user.test", "name", "tf-acc renamed"),
					resource.TestCheckResourceAttr("plex_managed_user.test", "restriction_profile", "little_kid"),
					resource.TestCheckResourceAttr("plex_managed_user.test", "protected", "false"),
					resource.TestCheckNoResourceAttr("plex_managed_user.test", "pin"),
				),
			},
			// No profile = unrestricted.
			{
				Config: cfg(`  name = "tf-acc renamed"`),
				Check:  resource.TestCheckNoResourceAttr("plex_managed_user.test", "restriction_profile"),
			},
			{ResourceName: "plex_managed_user.test", ImportState: true, ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"pin"}},
		},
	})
}

func testAccManagedUserGone(tok string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		c := plexapi.New("http://unused.invalid", tok, "test")
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "plex_managed_user" {
				continue
			}
			id, _ := strconv.Atoi(rs.Primary.ID)
			if _, err := c.ManagedUser(context.Background(), id); !errors.Is(err, plexapi.ErrNotFound) {
				return fmt.Errorf("managed user %s still there after destroy (err=%v)", rs.Primary.ID, err)
			}
		}
		return nil
	}
}

func TestManagedUserResource_invalid(t *testing.T) {
	for name, body := range map[string]string{
		"profile": `name = "x"
  restriction_profile = "adult"`,
		"pin": `name = "x"
  pin = "12"`,
		"name": `name = "  "`,
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      "resource \"plex_managed_user\" \"x\" {\n  " + body + "\n}\n",
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(`(Unknown restriction profile|PIN must be 4 digits|Name is empty)`),
				}},
			})
		})
	}
}
