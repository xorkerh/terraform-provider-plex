// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var (
	_ resource.Resource                   = &PlaylistResource{}
	_ resource.ResourceWithConfigure      = &PlaylistResource{}
	_ resource.ResourceWithValidateConfig = &PlaylistResource{}
	_ resource.ResourceWithImportState    = &PlaylistResource{}
)

// NewPlaylistResource is what provider.go registers.
func NewPlaylistResource() resource.Resource { return &PlaylistResource{} }

// PlaylistResource is one of the token owner's playlists, or one of their
// managed users': regular (items in order) or smart (Plex fills it from a
// library filter).
type PlaylistResource struct {
	client *plexapi.Client
}

type PlaylistResourceModel struct {
	ID            types.String `tfsdk:"id"`
	Type          types.String `tfsdk:"type"`
	Title         types.String `tfsdk:"title"`
	Summary       types.String `tfsdk:"summary"`
	Items         types.List   `tfsdk:"items"`
	LibraryID     types.String `tfsdk:"library_id"`
	Filter        types.String `tfsdk:"filter"`
	ManagedUserID types.String `tfsdk:"managed_user_id"`
}

var playlistTypes = []string{"video", "audio", "photo"}

func (r *PlaylistResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_playlist"
}

func (r *PlaylistResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	const kindNote = "Switching between a regular and a smart playlist makes a new one."
	resp.Schema = schema.Schema{
		MarkdownDescription: "A playlist belonging to the account whose token the provider uses, " +
			"or to one of its Plex Home's managed users (`managed_user_id`). " +
			"Give `items` for a regular playlist (you pick what's in it, and the order), or " +
			"`library_id` and `filter` for a smart one (Plex keeps it filled). " +
			"Destroying it removes the playlist, never what's in it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The playlist's rating key.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "What it plays: `video` (movies and episodes), `audio` (music) or `photo`. " +
					"Changing it makes a new playlist.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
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
			"items": schema.ListAttribute{
				MarkdownDescription: "Regular playlist: the ids (rating keys) of what's in it, in play order. " +
					"Each item can appear only once (Plex's rule). An empty list makes an empty playlist. " +
					"The `plex_library_items` data source looks ids up by title. " + kindNote,
				Optional:    true,
				ElementType: types.StringType,
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplaceIf(
					func(ctx context.Context, req planmodifier.ListRequest, resp *listplanmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = !req.State.Raw.IsNull() && switchesKind(req.StateValue.IsNull(), req.PlanValue.IsNull())
					}, kindNote, kindNote,
				)},
			},
			"managed_user_id": schema.StringAttribute{
				MarkdownDescription: "Make the playlist for a managed user of your Plex Home instead of yourself: " +
					"it shows in their Plex, not yours. Something must be shared with them on this server first, " +
					"so use `plex_shared_user.kid.managed_user_id`, which also makes Terraform remove the playlist " +
					"before the share. Changing it makes a new playlist.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"library_id": schema.StringAttribute{
				MarkdownDescription: "Smart playlist: the library it draws from, e.g. `plex_library.movies.id`. " +
					"A movie or TV library makes a `video` playlist (TV gives episodes), music makes `audio`, " +
					"photos make `photo`. Changing it makes a new playlist.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"filter": schema.StringAttribute{
				MarkdownDescription: "Smart playlist: a Plex library filter, the same form as `plex_collection`'s: " +
					"`field=value` pairs joined with `&`, e.g. `unwatched=1` or `year>>=1980&year<<=1989`. " +
					"Don't include `type=`; the provider adds it. Field names are checked against the library on apply. " + kindNote,
				Optional: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(
					func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = !req.State.Raw.IsNull() && switchesKind(req.StateValue.IsNull(), req.PlanValue.IsNull())
					}, kindNote, kindNote,
				)},
			},
		},
	}
}

func (r *PlaylistResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m PlaylistResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !m.Type.IsNull() && !m.Type.IsUnknown() && !slices.Contains(playlistTypes, m.Type.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Unknown playlist type",
			fmt.Sprintf("type is %q; use one of %s.", m.Type.ValueString(), quoted(playlistTypes)))
	}
	if v := m.ManagedUserID; !v.IsNull() && !v.IsUnknown() {
		if _, err := strconv.Atoi(v.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("managed_user_id"), "Not a user id",
				fmt.Sprintf("%q is not a plex.tv user id (they're numbers, e.g. plex_shared_user.kid.managed_user_id)", v.ValueString()))
		}
	}
	if m.Items.IsUnknown() || m.Filter.IsUnknown() || m.LibraryID.IsUnknown() {
		return
	}
	hasItems, hasFilter, hasLib := !m.Items.IsNull(), !m.Filter.IsNull(), !m.LibraryID.IsNull()
	switch {
	case hasItems && (hasFilter || hasLib):
		resp.Diagnostics.AddAttributeError(path.Root("items"), "Choose regular or smart",
			"Set items (a regular playlist) or library_id and filter (a smart one), not both.")
	case !hasItems && !hasFilter && !hasLib:
		resp.Diagnostics.AddAttributeError(path.Root("items"), "Regular or smart?",
			"Set items (a regular playlist; [] for an empty one) or library_id and filter (a smart one).")
	case hasFilter != hasLib:
		resp.Diagnostics.AddAttributeError(path.Root("filter"), "Smart playlists need both",
			"A smart playlist needs library_id (where to look) and filter (what to pick).")
	case hasItems:
		var ids []types.String
		resp.Diagnostics.Append(m.Items.ElementsAs(ctx, &ids, false)...)
		seen := map[string]bool{}
		for _, id := range ids {
			if id.IsUnknown() || id.IsNull() {
				continue
			}
			if seen[id.ValueString()] {
				resp.Diagnostics.AddAttributeError(path.Root("items"), "Item listed twice",
					fmt.Sprintf("%q appears more than once. A Plex playlist can hold an item only once.", id.ValueString()))
				return
			}
			seen[id.ValueString()] = true
		}
	}
}

func (r *PlaylistResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// clientFor is the client that owns m's playlist: the provider's own, or
// one acting as the managed user. The owner's token can edit a managed
// user's playlist but not delete it, so everything goes through theirs.
func (r *PlaylistResource) clientFor(ctx context.Context, m PlaylistResourceModel) (*plexapi.Client, error) {
	if m.ManagedUserID.IsNull() || m.ManagedUserID.IsUnknown() {
		return r.client, nil
	}
	id, err := strconv.Atoi(m.ManagedUserID.ValueString())
	if err != nil {
		return nil, fmt.Errorf("managed_user_id %q is not a number", m.ManagedUserID.ValueString())
	}
	c, err := r.client.AsManagedUser(ctx, id)
	if errors.Is(err, plexapi.ErrNoAccess) {
		return nil, fmt.Errorf("%w. Share a library with them first (plex_shared_user), "+
			"and set managed_user_id = plex_shared_user.<name>.managed_user_id so the share comes first", err)
	}
	return c, err
}

// input turns the plan into what plexapi needs, looking up the server's
// machine id and, for a smart playlist, the library's type.
func (r *PlaylistResource) input(ctx context.Context, c *plexapi.Client, m PlaylistResourceModel) (plexapi.PlaylistInput, string, error) {
	in := plexapi.PlaylistInput{
		Type:    m.Type.ValueString(),
		Title:   m.Title.ValueString(),
		Summary: m.Summary.ValueString(),
	}
	if m.Filter.IsNull() {
		in.Items = []string{}
		if d := m.Items.ElementsAs(ctx, &in.Items, false); d.HasError() {
			return in, "", errors.New(fmt.Sprint(d))
		}
	} else {
		in.Smart = true
		in.Section = m.LibraryID.ValueString()
		in.Filter = m.Filter.ValueString()
		lib, err := c.GetLibrary(ctx, in.Section)
		if err != nil {
			return in, "", fmt.Errorf("reading library %s: %w", in.Section, err)
		}
		in.LibraryType = lib.Type
	}
	srv, err := c.GetServer(ctx)
	if err != nil {
		return in, "", err
	}
	return in, srv.MachineIdentifier, nil
}

func (r *PlaylistResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan PlaylistResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.clientFor(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Creating playlist", err.Error())
		return
	}
	in, mid, err := r.input(ctx, c, plan)
	if err != nil {
		resp.Diagnostics.AddError("Creating playlist", err.Error())
		return
	}
	key, err := c.CreatePlaylist(ctx, mid, in)
	if key != "" {
		// Save the id even if filling it failed, so Terraform can clean up.
		plan.ID = types.StringValue(key)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
	if err != nil {
		resp.Diagnostics.AddError("Creating playlist", err.Error())
		return
	}
	r.readInto(ctx, c, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *PlaylistResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PlaylistResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.clientFor(ctx, state)
	if errors.Is(err, plexapi.ErrNotFound) {
		resp.State.RemoveResource(ctx) // the managed user is gone, and their playlists with them
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading playlist", err.Error())
		return
	}
	if gone := r.readInto(ctx, c, &state, &resp.Diagnostics); gone {
		resp.State.RemoveResource(ctx) // deleted in Plex: plan will recreate it
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// readInto fills m from Plex. It returns true if the playlist is gone.
func (r *PlaylistResource) readInto(ctx context.Context, c *plexapi.Client, m *PlaylistResourceModel, diags *diag.Diagnostics) bool {
	p, err := c.GetPlaylist(ctx, m.ID.ValueString())
	if errors.Is(err, plexapi.ErrNotFound) {
		return true
	}
	if err != nil {
		diags.AddError("Reading playlist", err.Error())
		return false
	}
	m.Type = types.StringValue(p.Type)
	m.Title = types.StringValue(p.Title)
	m.Summary = types.StringValue(p.Summary)
	if p.Smart {
		sec, filter := p.SmartSource()
		m.LibraryID = types.StringValue(sec)
		m.Filter = types.StringValue(filter)
		m.Items = types.ListNull(types.StringType)
		return false
	}
	entries, err := c.PlaylistEntries(ctx, m.ID.ValueString())
	if err != nil {
		diags.AddError("Reading playlist items", err.Error())
		return false
	}
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.RatingKey)
	}
	v, d := types.ListValueFrom(ctx, types.StringType, ids)
	diags.Append(d...)
	m.Items = v
	m.LibraryID = types.StringNull()
	m.Filter = types.StringNull()
	return false
}

func (r *PlaylistResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state PlaylistResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	c, err := r.clientFor(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Updating playlist", err.Error())
		return
	}
	in, mid, err := r.input(ctx, c, plan)
	if err != nil {
		resp.Diagnostics.AddError("Updating playlist", err.Error())
		return
	}
	if err := c.UpdatePlaylist(ctx, mid, plan.ID.ValueString(), in); err != nil {
		resp.Diagnostics.AddError("Updating playlist", err.Error())
		return
	}
	r.readInto(ctx, c, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *PlaylistResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PlaylistResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.clientFor(ctx, state)
	if errors.Is(err, plexapi.ErrNotFound) {
		return // the managed user is gone
	}
	if err != nil {
		resp.Diagnostics.AddError("Deleting playlist", err.Error())
		return
	}
	if err := c.DeletePlaylist(ctx, state.ID.ValueString()); err != nil && !errors.Is(err, plexapi.ErrNotFound) {
		resp.Diagnostics.AddError("Deleting playlist", err.Error())
	}
}

// ImportState takes the playlist's rating key, or <managed user id>:<key>
// for a managed user's playlist. Read fills in the rest.
func (r *PlaylistResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	user, key, found := strings.Cut(req.ID, ":")
	if !found {
		resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
		return
	}
	if _, err := strconv.Atoi(user); err != nil || key == "" {
		resp.Diagnostics.AddError("Bad import id",
			fmt.Sprintf("%q: use the playlist's id, or <managed user id>:<playlist id> for a managed user's playlist, e.g. 12345678:42", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("managed_user_id"), user)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), key)...)
}
