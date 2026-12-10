// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/xorkerh/terraform-provider-plex/internal/fakeplex"
)

// useFakePlex starts a fake Plex server for this test and points the
// provider at it (through PLEX_URL and PLEX_TOKEN, as a user would).
func useFakePlex(t *testing.T) *fakeplex.Server {
	t.Helper()
	s := fakeplex.New(t)
	t.Setenv("PLEX_URL", s.URL)
	t.Setenv("PLEX_TOKEN", fakeplex.Token)
	return s
}

func TestServerDataSource_fake(t *testing.T) {
	useFakePlex(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "plex_server" "this" {}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.plex_server.this", "name", "Fake Plex"),
				resource.TestCheckResourceAttr("data.plex_server.this", "id", "fake0000machine"),
				resource.TestCheckResourceAttr("data.plex_server.this", "platform", "Linux"),
			),
		}},
	})
}

// A library made by Terraform shows up in plex_libraries, and a change made
// outside Terraform (in "the Plex web app") shows in the next plan and is
// put back by apply.
func TestLibrariesDataSourceAndDrift_fake(t *testing.T) {
	s := useFakePlex(t)
	cfg := testAccLibraryConfig("Fake Movies", `"/media/b", "/media/a"`, "") + `
data "plex_libraries" "all" {
  depends_on = [plex_library.test]
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.plex_libraries.all", "libraries.#", "1"),
					resource.TestCheckResourceAttr("data.plex_libraries.all", "libraries.0.title", "Fake Movies"),
					resource.TestCheckTypeSetElemAttr("data.plex_libraries.all", "libraries.0.locations.*", "/media/a"),
				),
			},
			{
				PreConfig: func() { // rename it behind Terraform's back
					s.Mu.Lock()
					defer s.Mu.Unlock()
					for _, l := range s.Libraries {
						l.Title = "Renamed by hand"
					}
				},
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("plex_library.test", "title", "Fake Movies"),
			},
		},
	})
}

// choices is a map from each allowed value to Plex's label for it.
func TestLibrarySettingsDataSource_fake(t *testing.T) {
	useFakePlex(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: testAccLibraryConfig("Fake Movies", `"/media/a"`, "") + `
data "plex_library_settings" "test" { library_id = plex_library.test.id }
`,
			Check: resource.TestCheckTypeSetElemNestedAttrs("data.plex_library_settings.test", "settings.*", map[string]string{
				"name": "hidden", "choices.%": "3", "choices.1": "Exclude from home screen",
			}),
		}},
	})
}
