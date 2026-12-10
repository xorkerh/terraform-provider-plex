// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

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
	_ resource.Resource                   = &ItemArtResource{}
	_ resource.ResourceWithImportState    = &ItemArtResource{}
	_ resource.ResourceWithModifyPlan     = &ItemArtResource{}
	_ resource.ResourceWithValidateConfig = &ItemArtResource{}
)

func NewItemArtResource() resource.Resource { return &ItemArtResource{} }

// ItemArtResource uploads a poster, background or theme music for one item.
type ItemArtResource struct {
	client *plexapi.Client
}

type ItemArtResourceModel struct {
	ID             types.String `tfsdk:"id"`
	ItemID         types.String `tfsdk:"item_id"`
	Poster         types.String `tfsdk:"poster"`
	PosterSHA1     types.String `tfsdk:"poster_sha1"`
	Background     types.String `tfsdk:"background"`
	BackgroundSHA1 types.String `tfsdk:"background_sha1"`
	Theme          types.String `tfsdk:"theme"`
	ThemeSHA1      types.String `tfsdk:"theme_sha1"`
}

// artSlot is one of the three things this resource can set.
type artSlot struct {
	attr string // poster, background, theme
	kind plexapi.ArtKind
	what string // for the docs
}

var artSlots = []artSlot{
	{"poster", plexapi.Poster, "an image file (JPEG or PNG) to use as the poster"},
	{"background", plexapi.Background, "an image file (JPEG or PNG) to use as the background (Plex calls it art)"},
	{"theme", plexapi.Theme, "an audio file (MP3) to play as theme music, as Plex does for shows"},
}

// slot returns the file and hash attributes for one slot.
func (m *ItemArtResourceModel) slot(attr string) (file, sum *types.String) {
	switch attr {
	case "poster":
		return &m.Poster, &m.PosterSHA1
	case "background":
		return &m.Background, &m.BackgroundSHA1
	}
	return &m.Theme, &m.ThemeSHA1
}

// artBefore is what a slot had before this resource took it over, kept in
// private state so it can be put back.
type artBefore struct {
	Selected string `json:"selected"`
	Locked   bool   `json:"locked"`
}

const artBeforeKey = "before"

func getBefore(ctx context.Context, get func(context.Context, string) ([]byte, diag.Diagnostics), diags *diag.Diagnostics) map[string]artBefore {
	out := map[string]artBefore{}
	b, d := get(ctx, artBeforeKey)
	diags.Append(d...)
	if len(b) > 0 {
		if err := json.Unmarshal(b, &out); err != nil {
			diags.AddWarning("Ignoring saved art", "Couldn't read what the item had before: "+err.Error())
		}
	}
	return out
}

func setBefore(ctx context.Context, set func(context.Context, string, []byte) diag.Diagnostics, before map[string]artBefore, diags *diag.Diagnostics) {
	var b []byte
	if len(before) > 0 {
		b, _ = json.Marshal(before)
	}
	diags.Append(set(ctx, artBeforeKey, b)...)
}

func (r *ItemArtResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_item_art"
}

func (r *ItemArtResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			MarkdownDescription: "Same as `item_id`.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"item_id": schema.StringAttribute{
			MarkdownDescription: "The item's rating key, e.g. `data.plex_item.casino.id`.",
			Required:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
	}
	for _, s := range artSlots {
		attrs[s.attr] = schema.StringAttribute{
			MarkdownDescription: "Path to " + s.what + ".",
			Optional:            true,
		}
		attrs[s.attr+"_sha1"] = schema.StringAttribute{
			MarkdownDescription: "SHA-1 of the uploaded " + s.attr + " in use. Null if `" + s.attr +
				"` isn't set, or if something else has been picked in Plex since (the next apply puts this one back).",
			Computed: true,
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A custom poster, background or theme music for one movie, show, season, episode, " +
			"artist, album or track, uploaded from a file. Only the ones set here are managed. Changing a " +
			"file, or someone picking another image in Plex, shows up in the plan. Each one is locked so a " +
			"metadata refresh can't swap it out. Taking one out of the config, or removing the resource, " +
			"puts back whatever the item had before (after an import, which can't know that, Plex's own " +
			"first choice, or no theme music). Plex can't delete an upload, so old ones stay in the item's " +
			"list of choices in Plex. Use one `plex_item_art` per item. For a collection's poster, use " +
			"`plex_collection`'s `poster`.",
		Attributes: attrs,
	}
}

func (r *ItemArtResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ItemArtResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m ItemArtResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if m.Poster.IsNull() && m.Background.IsNull() && m.Theme.IsNull() {
		resp.Diagnostics.AddError("Nothing to set",
			"Set poster, background or theme. To give the item its own art back, remove the resource.")
	}
}

// ModifyPlan sets each *_sha1 to the hash of its file (null for a slot
// that isn't set), so a changed file, or a different choice in Plex,
// shows up as a change.
func (r *ItemArtResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var config ItemArtResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, s := range artSlots {
		file, _ := config.slot(s.attr)
		sum := types.StringNull()
		switch {
		case file.IsUnknown():
			sum = types.StringUnknown()
		case !file.IsNull():
			h, _, err := fileSHA1(file.ValueString())
			if err != nil {
				resp.Diagnostics.AddAttributeError(path.Root(s.attr), "Can't read the "+s.attr+" file", err.Error())
				continue
			}
			sum = types.StringValue(h)
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(s.attr+"_sha1"), sum)...)
	}
}

func (r *ItemArtResource) getItem(ctx context.Context, id string) (*plexapi.ItemDetail, error) {
	it, err := r.client.GetItem(ctx, id)
	if errors.Is(err, plexapi.ErrNotFound) {
		return nil, fmt.Errorf("there's no item %s on this server", id)
	}
	return it, err
}

// apply uploads each slot whose hash in the plan isn't what Plex has, and
// gives back each slot only the state had. before is updated as slots are
// taken over and given back.
func (r *ItemArtResource) apply(ctx context.Context, plan, state *ItemArtResourceModel, before map[string]artBefore) error {
	key := plan.ItemID.ValueString()
	it, err := r.getItem(ctx, key)
	if err != nil {
		return err
	}
	for _, s := range artSlots {
		file, sum := plan.slot(s.attr)
		had := false
		if state != nil {
			f, _ := state.slot(s.attr)
			had = !f.IsNull()
		}
		if file.IsNull() {
			if had {
				if err := r.release(ctx, it, s, before); err != nil {
					return err
				}
			}
			continue
		}
		sel, err := r.client.SelectedArt(ctx, key, s.kind)
		if err != nil {
			return err
		}
		if _, ok := before[s.attr]; !ok && !had {
			before[s.attr] = artBefore{Selected: sel, Locked: it.Locked(s.kind.Field)}
		}
		if s.kind.UploadSHA1(sel) == sum.ValueString() {
			continue
		}
		_, data, err := fileSHA1(file.ValueString())
		if err == nil {
			err = r.client.UploadArt(ctx, key, s.kind, data)
		}
		if err != nil {
			return fmt.Errorf("uploading the %s: %w", s.attr, err)
		}
		sel, err = r.client.SelectedArt(ctx, key, s.kind)
		if err != nil {
			return err
		}
		if s.kind.UploadSHA1(sel) != sum.ValueString() {
			return fmt.Errorf("uploaded the %s, but Plex has %q selected instead (can this kind of item have one?)", s.attr, sel)
		}
	}
	return nil
}

// release puts back what a slot had before this resource took it over.
// Without a record of that (after an import), it picks Plex's own first
// choice, or no theme music.
func (r *ItemArtResource) release(ctx context.Context, it *plexapi.ItemDetail, s artSlot, before map[string]artBefore) error {
	key := it.RatingKey
	b, known := before[s.attr]
	if !known {
		all, err := r.client.ListArt(ctx, key, s.kind)
		if err != nil {
			return err
		}
		for _, a := range all {
			if !s.kind.IsUpload(a.ID) {
				b.Selected = a.ID
				break
			}
		}
	}
	sel, err := r.client.SelectedArt(ctx, key, s.kind)
	if err != nil {
		return err
	}
	if sel != b.Selected && (b.Selected != "" || s.kind == plexapi.Theme) {
		if err := r.client.SelectArt(ctx, key, s.kind, b.Selected); err != nil {
			return fmt.Errorf("putting back the %s: %w", s.attr, err)
		}
	}
	if !b.Locked {
		if err := r.client.SetFields(ctx, it, nil, []string{s.kind.Field}); err != nil {
			return err
		}
	}
	delete(before, s.attr)
	return nil
}

func (r *ItemArtResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ItemArtResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	before := map[string]artBefore{}
	err := r.apply(ctx, &plan, nil, before)
	setBefore(ctx, resp.Private.SetKey, before, &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Uploading art", err.Error())
		return
	}
	plan.ID = plan.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

const artImportKey = "imported"

// Read sets each *_sha1 to the hash of the upload in use, for the slots
// this resource owns; null if something else is selected. Right after an
// import it takes every slot that has an upload selected.
func (r *ItemArtResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ItemArtResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key := state.ItemID.ValueString()
	if _, err := r.client.GetItem(ctx, key); errors.Is(err, plexapi.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	} else if err != nil {
		resp.Diagnostics.AddError("Reading art", err.Error())
		return
	}
	imported, d := req.Private.GetKey(ctx, artImportKey)
	resp.Diagnostics.Append(d...)
	for _, s := range artSlots {
		file, sum := state.slot(s.attr)
		// Owned: set in the config, or taken over by an import.
		if file.IsNull() && sum.IsNull() && imported == nil {
			*sum = types.StringNull()
			continue
		}
		sel, err := r.client.SelectedArt(ctx, key, s.kind)
		if err != nil {
			resp.Diagnostics.AddError("Reading the "+s.attr, err.Error())
			return
		}
		*sum = types.StringNull()
		if h := s.kind.UploadSHA1(sel); h != "" {
			*sum = types.StringValue(h)
		}
	}
	if imported != nil {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, artImportKey, nil)...)
	}
	state.ID = state.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ItemArtResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ItemArtResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// After an import the state has hashes but no files: treat a slot with
	// a hash as owned, so dropping it from the config gives it back.
	for _, s := range artSlots {
		f, h := state.slot(s.attr)
		if f.IsNull() && !h.IsNull() {
			*f = types.StringValue("(imported)")
		}
	}
	before := getBefore(ctx, req.Private.GetKey, &resp.Diagnostics)
	err := r.apply(ctx, &plan, &state, before)
	setBefore(ctx, resp.Private.SetKey, before, &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Changing art", err.Error())
		return
	}
	plan.ID = plan.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ItemArtResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ItemArtResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	it, err := r.client.GetItem(ctx, state.ItemID.ValueString())
	if errors.Is(err, plexapi.ErrNotFound) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Giving the art back", err.Error())
		return
	}
	before := getBefore(ctx, req.Private.GetKey, &resp.Diagnostics)
	for _, s := range artSlots {
		f, h := state.slot(s.attr)
		if f.IsNull() && h.IsNull() {
			continue
		}
		if err := r.release(ctx, it, s, before); err != nil {
			resp.Diagnostics.AddError("Giving the art back", err.Error())
			return
		}
	}
}

// ImportState takes the item's rating key. The next read takes over every
// slot with an upload selected.
func (r *ItemArtResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("item_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, artImportKey, []byte(`true`))...)
}
