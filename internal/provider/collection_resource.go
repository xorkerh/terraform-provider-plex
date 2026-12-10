// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var (
	_ resource.Resource                   = &CollectionResource{}
	_ resource.ResourceWithConfigure      = &CollectionResource{}
	_ resource.ResourceWithValidateConfig = &CollectionResource{}
	_ resource.ResourceWithImportState    = &CollectionResource{}
	_ resource.ResourceWithModifyPlan     = &CollectionResource{}
)

// NewCollectionResource is what provider.go registers.
func NewCollectionResource() resource.Resource { return &CollectionResource{} }

// CollectionResource is one collection: either regular (items picked by
// id) or smart (Plex fills it from a filter).
type CollectionResource struct {
	client *plexapi.Client
}

type CollectionResourceModel struct {
	ID        types.String `tfsdk:"id"`
	LibraryID types.String `tfsdk:"library_id"`
	Title     types.String `tfsdk:"title"`
	Summary   types.String `tfsdk:"summary"`
	Items     types.Set    `tfsdk:"items"`
	Ordered   types.List   `tfsdk:"ordered_items"`
	Filter    types.String `tfsdk:"filter"`

	Mode       types.String `tfsdk:"mode"`
	Sort       types.String `tfsdk:"sort"`
	Poster     types.String `tfsdk:"poster"`
	PosterSHA1 types.String `tfsdk:"poster_sha1"`
}

func (r *CollectionResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_collection"
}

// switchesKind is true when a change turns a regular collection into a
// smart one or back. Plex can't convert, so that means a new collection.
func switchesKind(stateNull, planNull bool) bool { return stateNull != planNull }

func (r *CollectionResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A collection in a Plex library. Give `items` for a regular collection " +
			"(you pick what's in it), or `filter` for a smart one (Plex keeps it filled). " +
			"Destroying it removes the collection, never the movies or shows in it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The collection's rating key.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"library_id": schema.StringAttribute{
				MarkdownDescription: "The library it belongs to, e.g. `plex_library.movies.id`. Changing it makes a new collection.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"title": schema.StringAttribute{
				MarkdownDescription: "Name shown in Plex.",
				Required:            true,
			},
			"summary": schema.StringAttribute{
				MarkdownDescription: "Description shown in Plex.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
			},
			"items": schema.SetAttribute{
				MarkdownDescription: "Regular collection: the ids (rating keys) of what's in it. " +
					"The `plex_library_items` data source looks them up by title. " +
					"Switching between `items` and `filter` makes a new collection.",
				Optional:    true,
				ElementType: types.StringType,
			},
			// No replace modifier on items or ordered_items: filter's catches a
			// switch between regular and smart in either direction, and moving
			// between items and ordered_items is an in-place change.
			"ordered_items": schema.ListAttribute{
				MarkdownDescription: "Regular collection in a set order: like `items`, but the collection " +
					"shows them in this order (`sort` becomes `custom`). Reordering them by hand in Plex " +
					"shows up in the next plan. Set this or `items`, not both.",
				Optional:    true,
				ElementType: types.StringType,
			},
			"mode": schema.StringAttribute{
				MarkdownDescription: "Plex's Collection Mode: " + quoted(choiceNames(collectionModes)) + ". " +
					"`hide` hides the collection itself; `hide_items` shows the collection in place of the movies in it; " +
					"`show_items` shows both. `default` follows the library's own setting.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("default"),
			},
			"sort": schema.StringAttribute{
				MarkdownDescription: "Order inside the collection: " + quoted(choiceNames(collectionSorts)) + ". " +
					"`custom` keeps the order you drag them into in Plex. Regular collections only: " +
					"a smart collection's order comes from its filter.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("release"),
			},
			"poster": schema.StringAttribute{
				MarkdownDescription: "Path to an image file (JPEG or PNG) to use as the poster. " +
					"Changing the file, or someone picking another poster in Plex, shows up in the plan. " +
					"Removing this leaves the current poster in place.",
				Optional: true,
			},
			"poster_sha1": schema.StringAttribute{
				MarkdownDescription: "SHA-1 of the uploaded poster in use, or null if it's Plex's own.",
				Computed:            true,
			},
			"filter": schema.StringAttribute{
				MarkdownDescription: "Smart collection: a Plex library filter, `field=value` pairs joined with `&`. " +
					"`>>=` means at least, `<<=` at most. Examples: `year>>=2000`, `title=Star Wars`, " +
					"`unwatched=1`, `year>>=1980&year<<=1989`. Don't include `type=`; the provider adds it. " +
					"`sort=` and `limit=` work too. Field names are checked against the library on apply, because Plex silently ignores one it doesn't know.",
				Optional: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(
					func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = !req.State.Raw.IsNull() && switchesKind(req.StateValue.IsNull(), req.PlanValue.IsNull())
					},
					"Switching between a regular and a smart collection makes a new one.",
					"Switching between a regular and a smart collection makes a new one.",
				)},
			},
		},
	}
}

// ValidateConfig: exactly one of items and filter.
func (r *CollectionResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m CollectionResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.Items.IsUnknown() || m.Filter.IsUnknown() || m.Ordered.IsUnknown() {
		return
	}
	checkChoice(collectionModes, "mode", m.Mode, &resp.Diagnostics)
	checkChoice(collectionSorts, "sort", m.Sort, &resp.Diagnostics)
	if !m.Ordered.IsNull() {
		checkOrdered(ctx, m, &resp.Diagnostics)
		return
	}
	// "release" is what Plex reports for every smart collection, so it's
	// allowed (and is what -generate-config-out writes); anything else isn't.
	if !m.Sort.IsNull() && !m.Sort.IsUnknown() && m.Sort.ValueString() != "release" && !m.Filter.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("sort"), "Smart collections can't be sorted here",
			"A smart collection's order comes from its filter; Plex refuses a sort for it. Remove sort (or leave it \"release\").")
	}
	hasItems := !m.Items.IsNull()
	hasFilter := !m.Filter.IsNull()
	switch {
	case hasItems && hasFilter:
		resp.Diagnostics.AddAttributeError(path.Root("filter"), "Choose regular or smart",
			"Set items (a regular collection) or filter (a smart one), not both.")
	case !hasItems && !hasFilter:
		resp.Diagnostics.AddAttributeError(path.Root("items"), "Empty collection",
			"Set items (a regular collection) or filter (a smart one).")
	case hasItems && len(m.Items.Elements()) == 0:
		resp.Diagnostics.AddAttributeError(path.Root("items"), "Empty collection",
			"items needs at least one id. (Is the expression that builds it matching nothing?)")
	}
}

func (r *CollectionResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// input turns the plan into what plexapi needs, looking up the library's
// type and the server's machine id on the way.
func (r *CollectionResource) input(ctx context.Context, m CollectionResourceModel) (plexapi.CollectionInput, string, error) {
	in := plexapi.CollectionInput{
		Section: m.LibraryID.ValueString(),
		Title:   m.Title.ValueString(),
		Summary: m.Summary.ValueString(),
	}
	lib, err := r.client.GetLibrary(ctx, in.Section)
	if err != nil {
		return in, "", fmt.Errorf("reading library %s: %w", in.Section, err)
	}
	in.LibraryType = lib.Type
	if !m.Ordered.IsNull() {
		if d := m.Ordered.ElementsAs(ctx, &in.Items, false); d.HasError() {
			return in, "", errors.New(fmt.Sprint(d))
		}
	} else if m.Filter.IsNull() {
		if d := m.Items.ElementsAs(ctx, &in.Items, false); d.HasError() {
			return in, "", errors.New(fmt.Sprint(d))
		}
	} else {
		in.Smart = true
		in.Filter = m.Filter.ValueString()
	}
	srv, err := r.client.GetServer(ctx)
	if err != nil {
		return in, "", err
	}
	return in, srv.MachineIdentifier, nil
}

func (r *CollectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan CollectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in, mid, err := r.input(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Creating collection", err.Error())
		return
	}
	key, err := r.client.CreateCollection(ctx, mid, in)
	if key != "" {
		// Save the id even if a later step failed, so Terraform can clean up.
		plan.ID = types.StringValue(key)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
	if err != nil {
		resp.Diagnostics.AddError("Creating collection", err.Error())
		return
	}
	r.applyExtras(ctx, &plan, nil, &resp.Diagnostics)
	r.applyOrder(ctx, &plan, &resp.Diagnostics)
	r.readInto(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *CollectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state CollectionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if gone := r.readInto(ctx, &state, &resp.Diagnostics); gone {
		resp.State.RemoveResource(ctx) // deleted in Plex: plan will recreate it
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// readInto fills m from Plex. It returns true if the collection is gone.
func (r *CollectionResource) readInto(ctx context.Context, m *CollectionResourceModel, diags *diag.Diagnostics) bool {
	c, err := r.client.GetCollection(ctx, m.ID.ValueString())
	if errors.Is(err, plexapi.ErrNotFound) {
		return true
	}
	if err != nil {
		diags.AddError("Reading collection", err.Error())
		return false
	}
	m.LibraryID = types.StringValue(fmt.Sprint(c.SectionID))
	m.Title = types.StringValue(c.Title)
	m.Summary = types.StringValue(c.Summary)
	r.readExtras(ctx, m, c, diags)
	if c.IsSmart() {
		m.Filter = types.StringValue(c.Filter())
		m.Items = types.SetNull(types.StringType)
		return false
	}
	ids, err := r.client.CollectionItems(ctx, m.ID.ValueString())
	if err != nil {
		diags.AddError("Reading collection items", err.Error())
		return false
	}
	m.Filter = types.StringNull()
	// Imported (neither set yet) with custom sort: the order is the point,
	// so adopt it as ordered_items.
	imported := m.Items.IsNull() && m.Ordered.IsNull()
	if !m.Ordered.IsNull() || (imported && m.Sort.ValueString() == "custom") {
		// In Plex's order (sort custom), so a hand reorder shows as drift.
		v, d := types.ListValueFrom(ctx, types.StringType, ids)
		diags.Append(d...)
		m.Ordered, m.Items = v, types.SetNull(types.StringType)
		return false
	}
	v, d := types.SetValueFrom(ctx, types.StringType, ids)
	if d.HasError() {
		diags.AddError("Reading collection items", fmt.Sprint(d))
		return false
	}
	m.Items = v
	return false
}

func (r *CollectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state CollectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	in, mid, err := r.input(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Updating collection", err.Error())
		return
	}
	if err := r.client.UpdateCollection(ctx, mid, plan.ID.ValueString(), in); err != nil {
		resp.Diagnostics.AddError("Updating collection", err.Error())
		return
	}
	r.applyExtras(ctx, &plan, &state, &resp.Diagnostics)
	r.applyOrder(ctx, &plan, &resp.Diagnostics)
	r.readInto(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *CollectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state CollectionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteCollection(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Deleting collection", err.Error())
	}
}

// ImportState takes the collection's rating key; Read fills in the rest.
func (r *CollectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
