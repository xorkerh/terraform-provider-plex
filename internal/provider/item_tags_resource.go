// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var (
	_ resource.Resource                   = &ItemTagsResource{}
	_ resource.ResourceWithImportState    = &ItemTagsResource{}
	_ resource.ResourceWithModifyPlan     = &ItemTagsResource{}
	_ resource.ResourceWithValidateConfig = &ItemTagsResource{}
)

func NewItemTagsResource() resource.Resource { return &ItemTagsResource{} }

// ItemTagsResource sets an item's genres, moods, styles and the like: each
// kind listed is set to exactly that list and locked.
type ItemTagsResource struct {
	client *plexapi.Client
}

type ItemTagsResourceModel struct {
	ID        types.String `tfsdk:"id"`
	ItemID    types.String `tfsdk:"item_id"`
	Genres    types.Set    `tfsdk:"genres"`
	Moods     types.Set    `tfsdk:"moods"`
	Styles    types.Set    `tfsdk:"styles"`
	Countries types.Set    `tfsdk:"countries"`
	Directors types.Set    `tfsdk:"directors"`
	Writers   types.Set    `tfsdk:"writers"`
	Producers types.Set    `tfsdk:"producers"`
	Similar   types.Set    `tfsdk:"similar"`
}

// tagKind is one kind of tag this resource can set.
type tagKind struct {
	attr  string   // attribute name
	field string   // Plex's field name (also the lock's name)
	types []string // item types the Plex web app lets you edit it on
	what  string   // for the docs
}

var tagKinds = []tagKind{
	{"genres", "genre", []string{"movie", "show", "artist", "album", "track"}, "Genres (movies, shows, artists, albums, tracks)."},
	{"moods", "mood", []string{"artist", "album", "track"}, "Moods (artists, albums, tracks)."},
	{"styles", "style", []string{"artist", "album"}, "Styles (artists, albums)."},
	{"countries", "country", []string{"movie", "artist"}, "Countries (movies, artists)."},
	{"directors", "director", []string{"movie", "episode"}, "Directors (movies, episodes)."},
	{"writers", "writer", []string{"movie", "episode"}, "Writers (movies, episodes)."},
	{"producers", "producer", []string{"movie"}, "Producers (movies)."},
	{"similar", "similar", []string{"artist"}, "Similar artists (artists)."},
}

// set returns the attribute for one kind.
func (m *ItemTagsResourceModel) set(attr string) *types.Set {
	switch attr {
	case "genres":
		return &m.Genres
	case "moods":
		return &m.Moods
	case "styles":
		return &m.Styles
	case "countries":
		return &m.Countries
	case "directors":
		return &m.Directors
	case "writers":
		return &m.Writers
	case "producers":
		return &m.Producers
	case "similar":
		return &m.Similar
	}
	panic("unknown tag kind " + attr)
}

// tagsBefore is what a kind had before this resource took it over, kept in
// private state (JSON attr -> tagsBefore) so letting go can put it back.
type tagsBefore struct {
	Tags   []string `json:"tags"`
	Locked bool     `json:"locked"`
}

const (
	tagsBeforeKey = "before"
	tagsImportKey = "imported"
)

func (r *ItemTagsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_item_tags"
}

func (r *ItemTagsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			MarkdownDescription: "Same as `item_id`.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"item_id": schema.StringAttribute{
			MarkdownDescription: "The item's rating key, e.g. from the `plex_item` data source. Changing it gives " +
				"the old item its tags back and manages the new one.",
			Required:      true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
	}
	for _, k := range tagKinds {
		attrs[k.attr] = schema.SetAttribute{
			MarkdownDescription: k.what + " Set exactly to this list (`[]` for none). Leave it out to leave them to Plex.",
			Optional:            true,
			ElementType:         types.StringType,
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Sets an item's genres, moods, styles, countries, directors, writers, producers or " +
			"similar artists. Each kind listed is set to exactly that list, replacing what Plex's agent found, " +
			"and locked so a metadata refresh can't change it; kinds left out aren't touched. Which kinds an item " +
			"has depends on its type (checked at plan time). Plex compares tags ignoring case and reuses a tag " +
			"that already exists in the library, so `noir` becomes `Noir` if that's there already; the plan " +
			"doesn't show that as a change. Removing a kind from the config, or destroying this resource, puts " +
			"back the list (and lock) it had before; after an import, which can't know that, it unlocks the " +
			"kind and refreshes the item so the agent fills it in again. Labels have their own resource, " +
			"`plex_item_labels`, and collections are `plex_collection`.",
		Attributes: attrs,
	}
}

func (r *ItemTagsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*plexapi.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("expected *plexapi.Client, got %T", req.ProviderData))
		return
	}
	r.client = client
}

// ValidateConfig wants at least one kind, and no tag twice in one list.
func (r *ItemTagsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m ItemTagsResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	given := false
	for _, k := range tagKinds {
		s := m.set(k.attr)
		if s.IsNull() {
			continue
		}
		given = true
		if s.IsUnknown() {
			continue
		}
		var tags []types.String
		resp.Diagnostics.Append(s.ElementsAs(ctx, &tags, false)...)
		seen := map[string]string{}
		for _, t := range tags {
			if t.IsUnknown() || t.IsNull() {
				continue
			}
			v := t.ValueString()
			if strings.TrimSpace(v) == "" {
				resp.Diagnostics.AddAttributeError(path.Root(k.attr), "Empty tag", "Tags can't be blank.")
			}
			if prev, ok := seen[strings.ToLower(v)]; ok {
				resp.Diagnostics.AddAttributeError(path.Root(k.attr), "Duplicate tag",
					fmt.Sprintf("%q and %q are the same tag to Plex, which ignores case. Keep one.", prev, v))
			}
			seen[strings.ToLower(v)] = v
		}
	}
	if !given {
		resp.Diagnostics.AddError("Nothing to set",
			"Give at least one of: genres, moods, styles, countries, directors, writers, producers, similar.")
	}
}

// ModifyPlan checks each kind given is one the item's type has.
func (r *ItemTagsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return
	}
	var plan ItemTagsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || plan.ItemID.IsUnknown() {
		return
	}
	it, err := r.client.GetItem(ctx, plan.ItemID.ValueString())
	if errors.Is(err, plexapi.ErrNotFound) {
		resp.Diagnostics.AddAttributeError(path.Root("item_id"), "No such item",
			fmt.Sprintf("Plex has no item with rating key %s.", plan.ItemID.ValueString()))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the item", err.Error())
		return
	}
	for _, k := range tagKinds {
		if plan.set(k.attr).IsNull() || slices.Contains(k.types, it.Type) {
			continue
		}
		var has []string
		for _, o := range tagKinds {
			if slices.Contains(o.types, it.Type) {
				has = append(has, o.attr)
			}
		}
		msg := fmt.Sprintf("A %s has no %s here.", it.Type, k.attr)
		if len(has) > 0 {
			msg += " A " + it.Type + " can have: " + strings.Join(has, ", ") + "."
		}
		resp.Diagnostics.AddAttributeError(path.Root(k.attr), "Not for this item", msg)
	}
}

func setOf(ctx context.Context, s types.Set) ([]string, error) {
	var out []string
	if d := s.ElementsAs(ctx, &out, false); d.HasError() {
		return nil, fmt.Errorf("reading tags: %v", d)
	}
	return out, nil
}

func getTagsBefore(ctx context.Context, get func(context.Context, string) ([]byte, diag.Diagnostics), diags *diag.Diagnostics) map[string]tagsBefore {
	out := map[string]tagsBefore{}
	b, d := get(ctx, tagsBeforeKey)
	diags.Append(d...)
	if len(b) > 0 {
		if err := json.Unmarshal(b, &out); err != nil {
			diags.AddWarning("Ignoring saved tags", "Couldn't read what the item had before: "+err.Error())
		}
	}
	return out
}

func setTagsBefore(ctx context.Context, set func(context.Context, string, []byte) diag.Diagnostics, before map[string]tagsBefore, diags *diag.Diagnostics) {
	var b []byte // nil deletes the key
	if len(before) > 0 {
		b, _ = json.Marshal(before)
	}
	diags.Append(set(ctx, tagsBeforeKey, b)...)
}

// apply makes the item's tags match plan, giving back each kind that state
// had and plan doesn't (plan nil: give back everything). before is updated
// as kinds are taken over and given back.
func (r *ItemTagsResource) apply(ctx context.Context, key string, plan, state *ItemTagsResourceModel, before map[string]tagsBefore) error {
	it, err := r.client.GetItem(ctx, key)
	if err != nil {
		return err
	}
	add, remove := map[string][]string{}, map[string][]string{}
	lock := map[string]bool{}
	want := map[string][]string{}
	refresh := false
	for _, k := range tagKinds {
		owned := state != nil && !state.set(k.attr).IsNull()
		cur := it.Tags(k.field)
		if plan != nil && !plan.set(k.attr).IsNull() {
			w, err := setOf(ctx, *plan.set(k.attr))
			if err != nil {
				return err
			}
			if _, ok := before[k.attr]; !ok && !owned {
				before[k.attr] = tagsBefore{Tags: cur, Locked: it.Locked(k.field)}
			}
			add[k.field], remove[k.field], lock[k.field] = minus(w, cur), minus(cur, w), true
			want[k.field] = w
			continue
		}
		if !owned {
			continue
		}
		if b, ok := before[k.attr]; ok {
			add[k.field], remove[k.field], lock[k.field] = minus(b.Tags, cur), minus(cur, b.Tags), b.Locked
			delete(before, k.attr)
		} else {
			lock[k.field] = false // imported: let the agent fill it in again
			refresh = true
		}
	}
	if err := r.client.SetTags(ctx, it, add, remove, lock); err != nil {
		return err
	}
	if refresh {
		if err := r.client.RefreshItem(ctx, key); err != nil {
			return err
		}
	}
	if len(want) == 0 {
		return nil
	}
	got, err := r.client.GetItem(ctx, key)
	if err != nil {
		return err
	}
	var wrong []string
	for _, k := range tagKinds {
		w, ok := want[k.field]
		if !ok {
			continue
		}
		have := got.Tags(k.field)
		if len(minus(w, have)) > 0 || len(minus(have, w)) > 0 || !got.Locked(k.field) {
			wrong = append(wrong, fmt.Sprintf("%s: wanted %q, Plex has %q (locked: %t)", k.attr, w, have, got.Locked(k.field)))
		}
	}
	if len(wrong) > 0 {
		return fmt.Errorf("not every tag stuck on this %s:\n  %s", got.Type, strings.Join(wrong, "\n  "))
	}
	return nil
}

func (r *ItemTagsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ItemTagsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	before := map[string]tagsBefore{}
	err := r.apply(ctx, plan.ItemID.ValueString(), &plan, nil, before)
	setTagsBefore(ctx, resp.Private.SetKey, before, &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Setting tags", err.Error())
		return
	}
	plan.ID = plan.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read sets each owned kind to what Plex has, keeping the config's
// spelling where Plex differs only in case. A kind someone unlocked in
// Plex reads as null, so the plan offers to set (and lock) it again.
// Right after an import it takes every locked kind the item's type has.
func (r *ItemTagsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ItemTagsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	it, err := r.client.GetItem(ctx, state.ItemID.ValueString())
	if errors.Is(err, plexapi.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading tags", err.Error())
		return
	}
	imported, d := req.Private.GetKey(ctx, tagsImportKey)
	resp.Diagnostics.Append(d...)
	for _, k := range tagKinds {
		s := state.set(k.attr)
		if s.IsNull() && (imported == nil || !slices.Contains(k.types, it.Type)) {
			continue
		}
		if !it.Locked(k.field) {
			*s = types.SetNull(types.StringType)
			continue
		}
		var mine []string
		if !s.IsNull() {
			if mine, err = setOf(ctx, *s); err != nil {
				resp.Diagnostics.AddError("Reading tags", err.Error())
				return
			}
		}
		have := it.Tags(k.field)
		for i, t := range have {
			if j := slices.IndexFunc(mine, func(m string) bool { return strings.EqualFold(m, t) }); j >= 0 {
				have[i] = mine[j]
			}
		}
		v, d := types.SetValueFrom(ctx, types.StringType, have)
		resp.Diagnostics.Append(d...)
		*s = v
	}
	if imported != nil {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, tagsImportKey, nil)...)
	}
	state.ID = state.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ItemTagsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ItemTagsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	before := getTagsBefore(ctx, req.Private.GetKey, &resp.Diagnostics)
	err := r.apply(ctx, plan.ItemID.ValueString(), &plan, &state, before)
	setTagsBefore(ctx, resp.Private.SetKey, before, &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Changing tags", err.Error())
		return
	}
	plan.ID = plan.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete gives back every kind this resource owns.
func (r *ItemTagsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ItemTagsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	before := getTagsBefore(ctx, req.Private.GetKey, &resp.Diagnostics)
	err := r.apply(ctx, state.ItemID.ValueString(), nil, &state, before)
	if errors.Is(err, plexapi.ErrNotFound) {
		return // the item is gone, and its tags with it
	}
	if err != nil {
		resp.Diagnostics.AddError("Giving the tags back", err.Error())
	}
}

// ImportState takes the item's rating key. The next read takes over every
// locked kind the item's type has.
func (r *ItemTagsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("item_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, tagsImportKey, []byte(`true`))...)
}
