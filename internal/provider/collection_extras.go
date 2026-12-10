// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"crypto/sha1" //nolint:gosec // matches Plex's poster ids, not used for security
	"encoding/hex"
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// choice pairs a word used in the config with the number Plex stores.
type choice struct{ name, plex string }

// collectionModes are the choices in Plex's "Collection Mode" menu.
var collectionModes = []choice{
	{"default", "-1"},   // Library default
	{"hide", "0"},       // Hide collection
	{"hide_items", "1"}, // Hide items in this collection
	{"show_items", "2"}, // Show this collection and its items
}

// collectionSorts are the choices in Plex's "Collection Sort" menu.
var collectionSorts = []choice{
	{"release", "0"}, // Release date
	{"alpha", "1"},   // Alphabetical
	{"custom", "2"},  // Custom (drag to order in Plex)
}

func choiceNames(cs []choice) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.name
	}
	return out
}

func quoted(names []string) string {
	return "`" + strings.Join(names, "`, `") + "`"
}

// toPlex turns a config word into Plex's number ("" if it isn't one).
func toPlex(cs []choice, name string) string {
	for _, c := range cs {
		if c.name == name {
			return c.plex
		}
	}
	return ""
}

// fromPlex turns Plex's number into the config word. Plex stores whatever
// number it's sent, so an odd one is shown as is; the plan then offers to
// put it back to the configured choice.
func fromPlex(cs []choice, plex, empty string) string {
	if plex == "" {
		plex = empty
	}
	for _, c := range cs {
		if c.plex == plex {
			return c.name
		}
	}
	return plex
}

func checkChoice(cs []choice, attr string, v types.String, diags *diag.Diagnostics) {
	if v.IsNull() || v.IsUnknown() || toPlex(cs, v.ValueString()) != "" {
		return
	}
	diags.AddAttributeError(path.Root(attr), "Unknown "+attr,
		fmt.Sprintf("%q isn't one of %s.", v.ValueString(), quoted(choiceNames(cs))))
}

// fileSHA1 is the hash Plex names an uploaded poster by.
func fileSHA1(file string) (string, []byte, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", nil, err
	}
	sum := sha1.Sum(b) //nolint:gosec // see import
	return hex.EncodeToString(sum[:]), b, nil
}

// ModifyPlan works out poster_sha1. With a poster file in the config it's
// that file's hash, so editing the image, or someone changing the poster
// in Plex, shows up as a change. Without one, the current poster is left
// alone and the value stays as it was.
func (r *CollectionResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var plan, config CollectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.Poster.IsUnknown() {
		return
	}
	// ordered_items with no sort in the config means custom, not the default.
	if !config.Ordered.IsNull() && config.Sort.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("sort"), types.StringValue("custom"))...)
	}
	var sum types.String
	if config.Poster.IsNull() {
		if req.State.Raw.IsNull() || len(resp.RequiresReplace) > 0 {
			// A new collection (or a replacement) starts with Plex's
			// collage; the real value is read back after apply.
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("poster_sha1"), types.StringUnknown())...)
			return
		}
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("poster_sha1"), &sum)...)
	} else {
		h, _, err := fileSHA1(config.Poster.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("poster"), "Can't read the poster file", err.Error())
			return
		}
		sum = types.StringValue(h)
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("poster_sha1"), sum)...)
}

// applyExtras sets mode and sort, and uploads the poster if the planned
// hash isn't what Plex has (before is nil when creating).
func (r *CollectionResource) applyExtras(ctx context.Context, plan, before *CollectionResourceModel, diags *diag.Diagnostics) {
	key := plan.ID.ValueString()
	sort := toPlex(collectionSorts, plan.Sort.ValueString())
	if !plan.Filter.IsNull() {
		sort = "" // smart: Plex answers 400; the filter decides the order
	}
	if err := r.client.SetCollectionPrefs(ctx, key, toPlex(collectionModes, plan.Mode.ValueString()), sort); err != nil {
		diags.AddError("Setting collection mode and sort", err.Error())
		return
	}
	if plan.Poster.IsNull() || (before != nil && before.PosterSHA1.Equal(plan.PosterSHA1)) {
		return
	}
	_, img, err := fileSHA1(plan.Poster.ValueString())
	if err == nil {
		err = r.client.UploadPoster(ctx, key, img)
	}
	if err != nil {
		diags.AddError("Uploading the poster", err.Error())
	}
}

// readExtras fills mode, sort and poster_sha1 from Plex.
func (r *CollectionResource) readExtras(ctx context.Context, m *CollectionResourceModel, c *plexapi.Collection, diags *diag.Diagnostics) {
	m.Mode = types.StringValue(fromPlex(collectionModes, c.Mode, "-1"))
	m.Sort = types.StringValue(fromPlex(collectionSorts, c.Sort, "0"))
	p, err := r.client.SelectedPoster(ctx, m.ID.ValueString())
	if err != nil {
		diags.AddError("Reading the collection's poster", err.Error())
		return
	}
	if h, ok := strings.CutPrefix(p, plexapi.PosterUploadPrefix); ok {
		m.PosterSHA1 = types.StringValue(h)
	} else {
		m.PosterSHA1 = types.StringNull() // Plex's own collage, or an agent's poster
	}
}

// checkOrdered validates ordered_items: alone (no items, no filter), not
// empty, no repeats, and sort (if set) custom.
func checkOrdered(ctx context.Context, m CollectionResourceModel, diags *diag.Diagnostics) {
	if !m.Items.IsNull() || !m.Filter.IsNull() {
		diags.AddAttributeError(path.Root("ordered_items"), "Choose one",
			"Set ordered_items, items or filter: only one of them.")
		return
	}
	if !m.Sort.IsNull() && !m.Sort.IsUnknown() && m.Sort.ValueString() != "custom" {
		diags.AddAttributeError(path.Root("sort"), "ordered_items needs custom sort",
			fmt.Sprintf("sort = %q would override the order you listed. Remove sort, or set it to \"custom\".", m.Sort.ValueString()))
	}
	var ids []types.String
	diags.Append(m.Ordered.ElementsAs(ctx, &ids, false)...)
	if len(ids) == 0 {
		diags.AddAttributeError(path.Root("ordered_items"), "Empty collection",
			"ordered_items needs at least one id. (Is the expression that builds it matching nothing?)")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id.IsUnknown() {
			continue
		}
		if seen[id.ValueString()] {
			diags.AddAttributeError(path.Root("ordered_items"), "Item listed twice",
				fmt.Sprintf("%s is in ordered_items more than once; a collection holds each item once.", id.ValueString()))
		}
		seen[id.ValueString()] = true
	}
}

// applyOrder puts ordered_items in order after the items are in place.
func (r *CollectionResource) applyOrder(ctx context.Context, plan *CollectionResourceModel, diags *diag.Diagnostics) {
	if plan.Ordered.IsNull() || diags.HasError() {
		return
	}
	var ids []string
	if d := plan.Ordered.ElementsAs(ctx, &ids, false); d.HasError() {
		diags.Append(d...)
		return
	}
	if err := r.client.OrderCollection(ctx, plan.ID.ValueString(), ids); err != nil {
		diags.AddError("Ordering the collection", err.Error())
	}
}
