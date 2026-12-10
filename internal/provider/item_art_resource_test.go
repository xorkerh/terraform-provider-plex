// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// artPNG writes a one-colour PNG and returns its path and SHA-1.
func artPNG(t *testing.T, w, h int, c color.RGBA) (string, string) {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	p := filepath.Join(t.TempDir(), fmt.Sprintf("%02x%02x%02x.png", c.R, c.G, c.B))
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	sum, _, err := fileSHA1(p)
	if err != nil {
		t.Fatal(err)
	}
	return p, sum
}

// artState is what an item has selected for each kind, and which are locked.
type artState struct {
	sel    map[string]string
	locked map[string]bool
}

func readArt(key string) (artState, error) {
	ctx := context.Background()
	c := testAccClient()
	s := artState{sel: map[string]string{}, locked: map[string]bool{}}
	it, err := c.GetItem(ctx, key)
	if err != nil {
		return s, err
	}
	for _, sl := range artSlots {
		id, err := c.SelectedArt(ctx, key, sl.kind)
		if err != nil {
			return s, err
		}
		s.sel[sl.attr] = id
		s.locked[sl.attr] = it.Locked(sl.kind.Field)
	}
	return s, nil
}

// artIs checks which upload (by SHA-1) each named slot has selected, and
// that it's locked; "-" means the slot must be as it was in orig.
func artIs(key string, orig artState, want map[string]string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		got, err := readArt(key)
		if err != nil {
			return err
		}
		for _, sl := range artSlots {
			w, ok := want[sl.attr]
			if !ok {
				continue
			}
			if w == "-" {
				if got.sel[sl.attr] != orig.sel[sl.attr] || got.locked[sl.attr] != orig.locked[sl.attr] {
					return fmt.Errorf("%s: has %q (locked %v), want it back as %q (locked %v)",
						sl.attr, got.sel[sl.attr], got.locked[sl.attr], orig.sel[sl.attr], orig.locked[sl.attr])
				}
				continue
			}
			if h := sl.kind.UploadSHA1(got.sel[sl.attr]); h != w {
				return fmt.Errorf("%s: has %q selected, want upload %s", sl.attr, got.sel[sl.attr], w)
			}
			if !got.locked[sl.attr] {
				return fmt.Errorf("%s: not locked", sl.attr)
			}
		}
		return nil
	}
}

func TestAccItemArtResource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1")
	}
	testAccPreCheck(t)
	key := testAccLabelItem(t).RatingKey
	orig, err := readArt(key)
	if err != nil {
		t.Fatal(err)
	}
	for _, sl := range artSlots {
		if sl.kind.IsUpload(orig.sel[sl.attr]) {
			t.Fatalf("item %s already has an uploaded %s selected; pick Plex's own first", key, sl.attr)
		}
	}
	p1, p1sum := artPNG(t, 200, 300, color.RGBA{0x33, 0x66, 0xaa, 0xff})
	p2, p2sum := artPNG(t, 200, 300, color.RGBA{0xaa, 0x33, 0x66, 0xff})
	bg, bgsum := artPNG(t, 320, 180, color.RGBA{0x66, 0xaa, 0x33, 0xff})
	tone, _ := filepath.Abs("testdata/tone.mp3")
	tonesum, _, err := fileSHA1(tone)
	if err != nil {
		t.Fatal(err)
	}
	cfg := func(body string) string {
		return fmt.Sprintf(`
resource "plex_item_art" "test" {
  item_id = %q
%s
}
`, key, body)
	}
	all := map[string]string{"poster": "-", "background": "-", "theme": "-"}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             artIs(key, orig, all),
		Steps: []resource.TestStep{
			{
				Config: cfg(fmt.Sprintf("  poster = %q\n  theme = %q\n", p1, tone)),
				Check: resource.ComposeTestCheckFunc(
					artIs(key, orig, map[string]string{"poster": p1sum, "theme": tonesum, "background": "-"}),
					resource.TestCheckResourceAttr("plex_item_art.test", "poster_sha1", p1sum),
					resource.TestCheckNoResourceAttr("plex_item_art.test", "background_sha1"),
				),
			},
			{
				// A new poster, a background, and the theme given back.
				Config: cfg(fmt.Sprintf("  poster = %q\n  background = %q\n", p2, bg)),
				Check:  artIs(key, orig, map[string]string{"poster": p2sum, "background": bgsum, "theme": "-"}),
			},
			{
				// Someone picks Plex's poster again: the next apply puts ours back.
				PreConfig: func() {
					if err := testAccClient().SelectArt(context.Background(), key, plexapi.Poster, orig.sel["poster"]); err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg(fmt.Sprintf("  poster = %q\n  background = %q\n", p2, bg)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("plex_item_art.test", plancheck.ResourceActionUpdate)},
				},
				Check: artIs(key, orig, map[string]string{"poster": p2sum, "background": bgsum}),
			},
			{
				ResourceName:            "plex_item_art.test",
				ImportState:             true,
				ImportStateId:           key,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"poster", "background", "theme"},
			},
			{
				// Forget the resource but leave the art in Plex...
				Config: `
removed {
  from = plex_item_art.test
  lifecycle { destroy = false }
}
`,
			},
			{
				// ...and import it: what came before is gone with the old state...
				Config:             cfg(fmt.Sprintf("  poster = %q\n  background = %q\n", p2, bg)),
				ResourceName:       "plex_item_art.test",
				ImportState:        true,
				ImportStateId:      key,
				ImportStatePersist: true,
			},
			{
				// ...so dropping the poster picks Plex's own first choice.
				Config: cfg(fmt.Sprintf("  background = %q\n", bg)),
				Check:  artIs(key, orig, map[string]string{"poster": "-", "background": bgsum}),
			},
		},
	})
}

func TestItemArtResource_invalid(t *testing.T) {
	for name, tc := range map[string]struct{ body, err string }{
		"nothing": {``, "Nothing to set"},
		"missing": {`poster = "/nonexistent/poster.png"`, "Can't read the poster file"},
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

resource "plex_item_art" "x" {
  item_id = "1"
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
