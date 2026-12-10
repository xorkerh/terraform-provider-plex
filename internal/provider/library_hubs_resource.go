// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var (
	_ resource.Resource                   = &LibraryHubsResource{}
	_ resource.ResourceWithImportState    = &LibraryHubsResource{}
	_ resource.ResourceWithValidateConfig = &LibraryHubsResource{}
)

func NewLibraryHubsResource() resource.Resource { return &LibraryHubsResource{} }

// LibraryHubsResource owns one library's rows: the ones listed are shown,
// in that order, with the switches given; every other row is hidden.
type LibraryHubsResource struct {
	client *plexapi.Client
}

type LibraryHubsResourceModel struct {
	ID        types.String `tfsdk:"id"`
	LibraryID types.String `tfsdk:"library_id"`
	Rows      types.List   `tfsdk:"rows"`
}

type hubRowModel struct {
	ID           types.String `tfsdk:"id"`
	CollectionID types.String `tfsdk:"collection_id"`
	Recommended  types.Bool   `tfsdk:"recommended"`
	Home         types.Bool   `tfsdk:"home"`
	SharedHome   types.Bool   `tfsdk:"shared_home"`
}

var hubRowAttrTypes = map[string]attr.Type{
	"id":            types.StringType,
	"collection_id": types.StringType,
	"recommended":   types.BoolType,
	"home":          types.BoolType,
	"shared_home":   types.BoolType,
}

func (r *LibraryHubsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_library_hubs"
}

func (r *LibraryHubsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The rows of one library's Recommended tab, and which of them appear on the Home screen " +
			"(Plex calls them hubs; it's Plex's \"Manage Recommendations\" screen). The rows listed are shown in that order; " +
			"**every row not listed is hidden**, and collection rows not listed are removed (the collections stay). " +
			"Plex keeps Continue Watching first, so the rows follow it. The `plex_library_hubs` data source lists a library's row ids. " +
			"Destroying this puts the library's rows back to Plex's defaults.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Same as `library_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"library_id": schema.StringAttribute{
				MarkdownDescription: "The library, e.g. `plex_library.movies.id`.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"rows": schema.ListNestedAttribute{
				MarkdownDescription: "The rows to show, in order. Each is a built-in row (`id`) or a collection (`collection_id`).",
				Required:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "A built-in row, e.g. `movie.recentlyadded`. Set this or `collection_id`.",
							Optional:            true,
						},
						"collection_id": schema.StringAttribute{
							MarkdownDescription: "A collection to show as a row, e.g. `plex_collection.favorites.id`. Set this or `id`.",
							Optional:            true,
						},
						"recommended": schema.BoolAttribute{
							MarkdownDescription: "Show it in the library's Recommended tab. Defaults to true.",
							Optional:            true,
							Computed:            true,
							Default:             booldefault.StaticBool(true),
						},
						"home": schema.BoolAttribute{
							MarkdownDescription: "Show it on your Home screen. Defaults to false.",
							Optional:            true,
							Computed:            true,
							Default:             booldefault.StaticBool(false),
						},
						"shared_home": schema.BoolAttribute{
							MarkdownDescription: "Show it on the Home screen of people you share this library with. Defaults to false.",
							Optional:            true,
							Computed:            true,
							Default:             booldefault.StaticBool(false),
						},
					},
				},
			},
		},
	}
}

func (r *LibraryHubsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig: each row is one kind, nothing twice, Continue Watching
// only first.
func (r *LibraryHubsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m LibraryHubsResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.Rows.IsUnknown() || m.Rows.IsNull() {
		return
	}
	var rows []hubRowModel
	resp.Diagnostics.Append(m.Rows.ElementsAs(ctx, &rows, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	seen := map[string]bool{}
	for i, row := range rows {
		p := path.Root("rows").AtListIndex(i)
		if row.ID.IsUnknown() || row.CollectionID.IsUnknown() {
			continue
		}
		hasID, hasColl := !row.ID.IsNull(), !row.CollectionID.IsNull()
		if hasID == hasColl {
			resp.Diagnostics.AddAttributeError(p, "Choose one", "Each row needs id (a built-in row) or collection_id, not both.")
			continue
		}
		key := "c:" + row.CollectionID.ValueString()
		if hasID {
			id := row.ID.ValueString()
			key = "i:" + id
			if plexapi.HubCollection(id) != "" {
				resp.Diagnostics.AddAttributeError(p.AtName("id"), "Use collection_id",
					fmt.Sprintf("%q is a collection's row: set collection_id = %q instead.", id, plexapi.HubCollection(id)))
			}
			if plexapi.IsPinnedHub(id) && i != 0 {
				resp.Diagnostics.AddAttributeError(p.AtName("id"), "Continue Watching comes first",
					"Plex keeps Continue Watching at the top and won't move it. List it first, or leave it out to hide it.")
			}
		}
		if seen[key] {
			resp.Diagnostics.AddAttributeError(p, "Row listed twice", "A row can appear only once.")
		}
		seen[key] = true
	}
}

// wanted turns the planned rows into Plex rows.
func wanted(ctx context.Context, section string, list types.List) ([]plexapi.Hub, diag.Diagnostics) {
	var rows []hubRowModel
	d := list.ElementsAs(ctx, &rows, false)
	hubs := make([]plexapi.Hub, 0, len(rows))
	for _, row := range rows {
		id := row.ID.ValueString()
		if !row.CollectionID.IsNull() {
			id = plexapi.CollectionHubID(section, row.CollectionID.ValueString())
		}
		hubs = append(hubs, plexapi.Hub{Identifier: id, Recommended: row.Recommended.ValueBool(),
			OwnHome: row.Home.ValueBool(), SharedHome: row.SharedHome.ValueBool()})
	}
	return hubs, d
}

func sameFlags(a, b plexapi.Hub) bool {
	return a.Recommended == b.Recommended && a.OwnHome == b.OwnHome && a.SharedHome == b.SharedHome
}

// apply makes the library's rows match want: switches, collection rows
// added or removed, unlisted rows hidden, then the order.
func (r *LibraryHubsResource) apply(ctx context.Context, section string, want []plexapi.Hub) error {
	cur, err := r.client.Hubs(ctx, section)
	if err != nil {
		return err
	}
	have := map[string]plexapi.Hub{}
	for _, h := range cur {
		have[h.Identifier] = h
	}
	listed := map[string]bool{}
	for _, w := range want {
		listed[w.Identifier] = true
		h, ok := have[w.Identifier]
		switch {
		case !ok && plexapi.HubCollection(w.Identifier) != "":
			err = r.client.AddCollectionHub(ctx, section, plexapi.HubCollection(w.Identifier), w)
		case !ok:
			err = fmt.Errorf("library %s has no row %q (the plex_library_hubs data source lists its rows)", section, w.Identifier)
		case !sameFlags(h, w):
			err = r.client.SetHub(ctx, section, w)
		}
		if err != nil {
			return err
		}
	}
	for _, h := range cur {
		switch {
		case listed[h.Identifier]:
		case plexapi.HubCollection(h.Identifier) != "":
			err = r.client.RemoveHub(ctx, section, h.Identifier)
		case h.Recommended || h.OwnHome || h.SharedHome:
			err = r.client.SetHub(ctx, section, plexapi.Hub{Identifier: h.Identifier})
		}
		if err != nil {
			return err
		}
	}
	return r.order(ctx, section, want)
}

// order moves the listed rows into place under Continue Watching. It does
// nothing if they're already in order.
func (r *LibraryHubsResource) order(ctx context.Context, section string, want []plexapi.Hub) error {
	cur, err := r.client.Hubs(ctx, section)
	if err != nil {
		return err
	}
	var ids []string
	for _, w := range want {
		if !plexapi.IsPinnedHub(w.Identifier) {
			ids = append(ids, w.Identifier)
		}
	}
	prev := ""
	var got []string
	for i, h := range cur {
		if i == 0 && plexapi.IsPinnedHub(h.Identifier) {
			prev = h.Identifier
			continue
		}
		got = append(got, h.Identifier)
	}
	if len(got) >= len(ids) && equalStrings(got[:len(ids)], ids) {
		return nil
	}
	for _, id := range ids {
		if err := r.client.MoveHub(ctx, section, id, prev); err != nil {
			return err
		}
		prev = id
	}
	return nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// read lists the rows that belong in state, in Plex's order: the ones
// known before (planned or in state), plus any that are showing or are
// collection rows. Hidden rows nobody listed are left out, so turning one
// on in Plex shows up as drift.
func (r *LibraryHubsResource) read(ctx context.Context, section string, known []plexapi.Hub) (types.List, error) {
	hubs, err := r.client.Hubs(ctx, section)
	if err != nil {
		return types.ListNull(types.ObjectType{AttrTypes: hubRowAttrTypes}), err
	}
	keep := map[string]bool{}
	for _, k := range known {
		keep[k.Identifier] = true
	}
	var rows []hubRowModel
	for _, h := range hubs {
		coll := plexapi.HubCollection(h.Identifier)
		if !keep[h.Identifier] && coll == "" && !h.Recommended && !h.OwnHome && !h.SharedHome {
			continue
		}
		row := hubRowModel{ID: types.StringValue(h.Identifier), CollectionID: types.StringNull(),
			Recommended: types.BoolValue(h.Recommended), Home: types.BoolValue(h.OwnHome), SharedHome: types.BoolValue(h.SharedHome)}
		if coll != "" {
			row.ID, row.CollectionID = types.StringNull(), types.StringValue(coll)
		}
		rows = append(rows, row)
	}
	if rows == nil {
		rows = []hubRowModel{}
	}
	list, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: hubRowAttrTypes}, rows)
	if d.HasError() {
		return list, errors.New(fmt.Sprint(d))
	}
	return list, nil
}

func (r *LibraryHubsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan LibraryHubsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LibraryHubsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan LibraryHubsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// write applies the plan and reads the result back into m.
func (r *LibraryHubsResource) write(ctx context.Context, m *LibraryHubsResourceModel, diags *diag.Diagnostics) {
	section := m.LibraryID.ValueString()
	m.ID = types.StringValue(section)
	want, d := wanted(ctx, section, m.Rows)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	if err := r.apply(ctx, section, want); err != nil {
		diags.AddError("Setting the library's rows", err.Error())
		return
	}
	rows, err := r.read(ctx, section, want)
	if err != nil {
		diags.AddError("Reading the library's rows", err.Error())
		return
	}
	m.Rows = rows
}

func (r *LibraryHubsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state LibraryHubsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	section := state.ID.ValueString()
	var known []plexapi.Hub
	if !state.Rows.IsNull() {
		k, d := wanted(ctx, section, state.Rows)
		resp.Diagnostics.Append(d...)
		known = k
	}
	rows, err := r.read(ctx, section, known)
	if errors.Is(err, plexapi.ErrNotFound) {
		resp.State.RemoveResource(ctx) // the library is gone
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the library's rows", err.Error())
		return
	}
	state.LibraryID = types.StringValue(section)
	state.Rows = rows
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *LibraryHubsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state LibraryHubsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.ResetHubs(ctx, state.ID.ValueString())
	if err != nil && !errors.Is(err, plexapi.ErrNotFound) {
		resp.Diagnostics.AddError("Resetting the library's rows", err.Error())
	}
}

// ImportState takes the library id. The rows showing now become the list.
func (r *LibraryHubsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("rows"), types.ListNull(types.ObjectType{AttrTypes: hubRowAttrTypes}))...)
}
