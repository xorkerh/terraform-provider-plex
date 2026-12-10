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

// Two harmless settings on the test server: when the nightly maintenance
// window opens, and verbose logging. Destroy only forgets them (by design),
// so the test puts back what it found.
func TestAccServerSettingsResource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1")
	}
	testAccPreCheck(t)
	ctx := context.Background()
	c := plexapi.New(os.Getenv("PLEX_URL"), os.Getenv("PLEX_TOKEN"), "test")
	start, err := prefValues(c, "ButlerStartHour", "LogVerbose")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.SetPrefs(ctx, start); err != nil {
			t.Errorf("putting the settings back: %v", err)
		}
	})
	hour := "3"
	if start["ButlerStartHour"] == hour {
		hour = "4"
	}
	verbose := map[string]string{"true": "false", "false": "true"}[start["LogVerbose"]]

	cfg := func(body string) string {
		return fmt.Sprintf(`
resource "plex_server_settings" "this" {
  settings = {
%s
  }
}
`, body)
	}
	both := fmt.Sprintf("    ButlerStartHour = %q\n    LogVerbose      = %q", hour, verbose)
	const addr = "plex_server_settings.this"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		// Destroy leaves the values where they are.
		CheckDestroy: func(*terraform.State) error {
			return prefsAre(c, map[string]string{"ButlerStartHour": hour, "LogVerbose": verbose})
		},
		Steps: []resource.TestStep{
			{
				Config: cfg(both),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(addr, "id"),
					resource.TestCheckResourceAttr(addr, "settings.%", "2"),
					func(*terraform.State) error {
						return prefsAre(c, map[string]string{"ButlerStartHour": hour, "LogVerbose": verbose})
					},
				),
			},
			// A change made in the web app shows up and is put right.
			{
				PreConfig: func() {
					if err := c.SetPrefs(ctx, map[string]string{"ButlerStartHour": start["ButlerStartHour"]}); err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg(both),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
				}},
				Check: func(*terraform.State) error {
					return prefsAre(c, map[string]string{"ButlerStartHour": hour})
				},
			},
			{
				ResourceName: addr, ImportState: true, ImportStateVerify: true,
				ImportStateId: "ButlerStartHour,LogVerbose",
			},
			// Letting go of one leaves it alone.
			{
				Config: cfg(fmt.Sprintf("    ButlerStartHour = %q", hour)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "settings.%", "1"),
					func(*terraform.State) error { return prefsAre(c, map[string]string{"LogVerbose": verbose}) },
				),
			},
			{
				Config:      cfg(`    ButlerStartHour = "banana"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`takes a whole number`),
			},
			{
				Config:      cfg(`    LogVerbose = "yes"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`on/off setting`),
			},
			{
				Config:      cfg(`    butlerStartHour = "3"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`ButlerStartHour`),
			},
			{
				ResourceName: addr, ImportState: true, ImportStateId: "NoSuchSetting",
				ExpectError: regexp.MustCompile(`Unknown Plex setting`),
			},
		},
	})
}

func prefValues(c *plexapi.Client, names ...string) (map[string]string, error) {
	prefs, err := c.ListPrefs(context.Background())
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, p := range prefs {
		for _, n := range names {
			if p.ID == n {
				out[n] = p.ValueString()
			}
		}
	}
	if len(out) != len(names) {
		return nil, fmt.Errorf("found %v of %v", out, names)
	}
	return out, nil
}

func prefsAre(c *plexapi.Client, want map[string]string) error {
	names := make([]string, 0, len(want))
	for n := range want {
		names = append(names, n)
	}
	got, err := prefValues(c, names...)
	if err != nil {
		return err
	}
	for n, v := range want {
		if got[n] != v {
			return fmt.Errorf("%s is %q, want %q", n, got[n], v)
		}
	}
	return nil
}
