// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// Webhooks live on the real plex.tv account, so this only runs with
// PLEX_WEBHOOK_TEST=1 and the owner's token (never in CI). It uses
// example.invalid URLs, which can never resolve.
func TestAccWebhookResource(t *testing.T) {
	if os.Getenv("PLEX_WEBHOOK_TEST") != "1" {
		t.Skip("set PLEX_WEBHOOK_TEST=1 to run; it edits the plex.tv account's webhooks")
	}
	a := "https://tf-acc-a.example.invalid/hook"
	b := "http://tf-acc-b.example.invalid:8123/api/webhook/x?y=1&z=2"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWebhooksGone(a, b),
		Steps: []resource.TestStep{
			{
				Config: testAccWebhookConfig(a),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_webhook.test", "url", a),
					resource.TestCheckResourceAttr("plex_webhook.test", "id", a),
					resource.TestCheckTypeSetElemAttr("data.plex_webhooks.all", "urls.*", a),
				),
			},
			// Changing the URL replaces it; the old one must be gone.
			{
				Config: testAccWebhookConfig(b),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("plex_webhook.test", "url", b),
					testAccWebhooksGone(a),
				),
			},
			{ResourceName: "plex_webhook.test", ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestAccWebhookResource_invalid(t *testing.T) {
	for _, u := range []string{"ftp://x.example.invalid/", "not a url", "https://"} {
		t.Run(u, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      fmt.Sprintf("resource \"plex_webhook\" \"x\" {\n  url = %q\n}\n", u),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile("Not a web address"),
				}},
			})
		})
	}
}

func testAccWebhookConfig(u string) string {
	return fmt.Sprintf(`
resource "plex_webhook" "test" {
  url = %q
}

data "plex_webhooks" "all" {
  depends_on = [plex_webhook.test]
}
`, u)
}

func testAccWebhooksGone(urls ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		c := plexapi.New(os.Getenv("PLEX_URL"), os.Getenv("PLEX_TOKEN"), "test")
		have, err := c.Webhooks(context.Background())
		if err != nil {
			return err
		}
		for _, u := range urls {
			if slices.Contains(have, u) {
				return fmt.Errorf("webhook %s still exists", u)
			}
		}
		return nil
	}
}
