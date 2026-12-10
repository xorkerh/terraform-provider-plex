// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var (
	_ resource.Resource                   = &ItemMetadataResource{}
	_ resource.ResourceWithImportState    = &ItemMetadataResource{}
	_ resource.ResourceWithValidateConfig = &ItemMetadataResource{}
)

func NewItemMetadataResource() resource.Resource { return &ItemMetadataResource{} }

// ItemMetadataResource sets and locks some of one item's metadata fields
// (title, summary, release date...). It owns only the fields it lists.
type ItemMetadataResource struct {
	client *plexapi.Client
}

type ItemMetadataResourceModel struct {
	ID            types.String `tfsdk:"id"`
	ItemID        types.String `tfsdk:"item_id"`
	Title         types.String `tfsdk:"title"`
	SortTitle     types.String `tfsdk:"sort_title"`
	OriginalTitle types.String `tfsdk:"original_title"`
	Summary       types.String `tfsdk:"summary"`
	Tagline       types.String `tfsdk:"tagline"`
	Studio        types.String `tfsdk:"studio"`
	ContentRating types.String `tfsdk:"content_rating"`
	ReleaseDate   types.String `tfsdk:"release_date"`
	Year          types.Int64  `tfsdk:"year"`
	Edition       types.String `tfsdk:"edition"`
}

// metaField is one field this resource can manage: its attribute name, its
// Plex name, and what the docs say about it.
type metaField struct {
	attr, plex, doc string
}

var metaFields = []metaField{
	{"title", "title", "The title."},
	{"sort_title", "titleSort", "The title to sort by, e.g. `Dark Knight, The`. Empty means sort by `title`."},
	{"original_title", "originalTitle", "The title in its original language."},
	{"summary", "summary", "The summary. Line breaks are kept."},
	{"tagline", "tagline", "The tagline."},
	{"studio", "studio", "The studio."},
	{"content_rating", "contentRating", "The content rating, e.g. `PG-13`. This is what a `plex_shared_user` filter's `allowed_ratings` compares against."},
	{"release_date", "originallyAvailableAt", "The release date, as `YYYY-MM-DD`. Setting it doesn't change `year`."},
	{"year", "year", "The year. Plex can't clear a year, so leaving it out (or removing the resource) gives it back to Plex instead."},
	{"edition", "editionTitle", "The edition, e.g. `Director's Cut` (movies only). Empty means none."},
}

// strs returns pointers to the model's text fields by attribute name.
func (m *ItemMetadataResourceModel) strs() map[string]*types.String {
	return map[string]*types.String{
		"title": &m.Title, "sort_title": &m.SortTitle, "original_title": &m.OriginalTitle,
		"summary": &m.Summary, "tagline": &m.Tagline, "studio": &m.Studio,
		"content_rating": &m.ContentRating, "release_date": &m.ReleaseDate, "edition": &m.Edition,
	}
}

// values returns the fields the model sets, by Plex name, as Plex text.
// Unknown values are skipped (they only reach here in ValidateConfig).
func (m *ItemMetadataResourceModel) values() map[string]string {
	out := map[string]string{}
	strs := m.strs()
	for _, f := range metaFields {
		if f.attr == "year" {
			if !m.Year.IsNull() && !m.Year.IsUnknown() {
				out[f.plex] = strconv.FormatInt(m.Year.ValueInt64(), 10)
			}
			continue
		}
		if v := strs[f.attr]; !v.IsNull() && !v.IsUnknown() {
			out[f.plex] = v.ValueString()
		}
	}
	return out
}

// owned returns the Plex names of the fields the model sets.
func (m *ItemMetadataResourceModel) owned() []string {
	var out []string
	vals := m.values()
	for _, f := range metaFields {
		if _, ok := vals[f.plex]; ok {
			out = append(out, f.plex)
		}
	}
	return out
}

// take sets one field in the model from the item, or to null.
func (m *ItemMetadataResourceModel) take(f metaField, it *plexapi.ItemDetail, keep bool) {
	if f.attr == "year" {
		m.Year = types.Int64Null()
		if keep && it.Year != 0 {
			m.Year = types.Int64Value(int64(it.Year))
		}
		return
	}
	v := m.strs()[f.attr]
	*v = types.StringNull()
	if keep {
		*v = types.StringValue(it.FieldValue(f.plex))
	}
}

func (r *ItemMetadataResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_item_metadata"
}

func (r *ItemMetadataResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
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
	for _, f := range metaFields {
		if f.attr == "year" {
			attrs[f.attr] = schema.Int64Attribute{MarkdownDescription: f.doc, Optional: true}
			continue
		}
		attrs[f.attr] = schema.StringAttribute{MarkdownDescription: f.doc, Optional: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Metadata on one movie, show, season, episode, artist, album or track: its title, " +
			"sort title, summary, release date and so on. Each field set here is also locked, the way " +
			"Plex locks a field you edit by hand, so a metadata refresh can't change it back. Only the " +
			"fields listed here are managed: leaving one out leaves it to Plex. Taking a field out of the " +
			"config, or removing the resource, unlocks those fields and refreshes the item, so Plex puts " +
			"its own values back. Use one `plex_item_metadata` per item. Not every item has every field " +
			"(only movies have an edition, for example): a field Plex doesn't keep is an error.",
		Attributes: attrs,
	}
}

func (r *ItemMetadataResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

var dateRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// ValidateConfig: at least one field, a title that isn't blank, a real
// date, and a year Plex would take.
func (r *ItemMetadataResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m ItemMetadataResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	some := !m.Year.IsNull()
	for _, v := range m.strs() {
		some = some || !v.IsNull()
	}
	if !some {
		resp.Diagnostics.AddError("No fields",
			"Set at least one field (title, summary...). To give every field back to Plex, remove the resource.")
	}
	if !m.Title.IsNull() && !m.Title.IsUnknown() && strings.TrimSpace(m.Title.ValueString()) == "" {
		resp.Diagnostics.AddAttributeError(path.Root("title"), "Blank title", "An item needs a title.")
	}
	if d := m.ReleaseDate; !d.IsNull() && !d.IsUnknown() && d.ValueString() != "" {
		if _, err := time.Parse("2006-01-02", d.ValueString()); err != nil || !dateRE.MatchString(d.ValueString()) {
			resp.Diagnostics.AddAttributeError(path.Root("release_date"), "Bad release date",
				fmt.Sprintf("%q isn't a date written as YYYY-MM-DD.", d.ValueString()))
		}
	}
	if y := m.Year; !y.IsNull() && !y.IsUnknown() && (y.ValueInt64() < 1 || y.ValueInt64() > 9999) {
		resp.Diagnostics.AddAttributeError(path.Root("year"), "Bad year",
			fmt.Sprintf("%d isn't a year Plex can show.", y.ValueInt64()))
	}
}

func (r *ItemMetadataResource) getItem(ctx context.Context, id string) (*plexapi.ItemDetail, error) {
	it, err := r.client.GetItem(ctx, id)
	if errors.Is(err, plexapi.ErrNotFound) {
		return nil, fmt.Errorf("there's no item %s on this server", id)
	}
	return it, err
}

// apply sets the plan's fields, unlocks the ones only the state had, then
// checks that Plex kept what it was sent. It refreshes the item if it
// unlocked anything, so those fields go back to Plex's values.
func (r *ItemMetadataResource) apply(ctx context.Context, plan, state *ItemMetadataResourceModel) error {
	id := plan.ItemID.ValueString()
	it, err := r.getItem(ctx, id)
	if err != nil {
		return err
	}
	set := plan.values()
	var unlock []string
	if state != nil {
		for _, name := range state.owned() {
			if _, ok := set[name]; !ok {
				unlock = append(unlock, name)
			}
		}
	}
	if err := r.client.SetFields(ctx, it, set, unlock); err != nil {
		return err
	}
	if len(unlock) > 0 {
		if err := r.client.RefreshItem(ctx, id); err != nil {
			return err
		}
	}
	got, err := r.getItem(ctx, id)
	if err != nil {
		return err
	}
	var bad []string
	for _, f := range metaFields {
		want, ok := set[f.plex]
		if !ok {
			continue
		}
		if have := got.FieldValue(f.plex); have != want || !got.Locked(f.plex) {
			bad = append(bad, fmt.Sprintf("%s: sent %q, Plex has %q", f.attr, want, have))
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("Plex didn't keep every field on this %s (not every kind of item has every field):\n%s",
			got.Type, strings.Join(bad, "\n"))
	}
	return nil
}

func (r *ItemMetadataResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ItemMetadataResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, &plan, nil); err != nil {
		resp.Diagnostics.AddError("Setting metadata", err.Error())
		return
	}
	plan.ID = plan.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

const importKey = "imported"

// Read reports each field this resource owns as Plex has it. A field
// someone has unlocked in Plex reads as null, so the next plan locks it
// again. Right after an import it adopts every locked field.
func (r *ItemMetadataResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ItemMetadataResourceModel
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
		resp.Diagnostics.AddError("Reading metadata", err.Error())
		return
	}
	imported, d := req.Private.GetKey(ctx, importKey)
	resp.Diagnostics.Append(d...)
	owned := map[string]bool{}
	for _, name := range state.owned() {
		owned[name] = true
	}
	for _, f := range metaFields {
		mine := owned[f.plex] || imported != nil
		state.take(f, it, mine && it.Locked(f.plex))
	}
	if imported != nil {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importKey, nil)...)
	}
	state.ID = state.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ItemMetadataResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ItemMetadataResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, &plan, &state); err != nil {
		resp.Diagnostics.AddError("Changing metadata", err.Error())
		return
	}
	plan.ID = plan.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete unlocks the fields this resource owns and refreshes the item, so
// Plex puts its own values back.
func (r *ItemMetadataResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ItemMetadataResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	it, err := r.client.GetItem(ctx, state.ItemID.ValueString())
	if errors.Is(err, plexapi.ErrNotFound) {
		return
	}
	if err == nil {
		err = r.client.SetFields(ctx, it, nil, state.owned())
	}
	if err == nil {
		err = r.client.RefreshItem(ctx, it.RatingKey)
	}
	if err != nil {
		resp.Diagnostics.AddError("Giving metadata back to Plex", err.Error())
	}
}

// ImportState takes the item's rating key. The next read adopts every
// field that's locked on the item.
func (r *ItemMetadataResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("item_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, importKey, []byte(`true`))...)
}
