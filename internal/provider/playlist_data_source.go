// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var _ datasource.DataSourceWithConfigure = &PlaylistDataSource{}

func NewPlaylistDataSource() datasource.DataSource { return &PlaylistDataSource{} }

// PlaylistDataSource finds an existing playlist by title: the token's own,
// or a managed user's.
type PlaylistDataSource struct {
	client *plexapi.Client
}

type PlaylistDataSourceModel struct {
	Title         types.String `tfsdk:"title"`
	ManagedUserID types.String `tfsdk:"managed_user_id"`
	ID            types.String `tfsdk:"id"`
	Type          types.String `tfsdk:"type"`
	Smart         types.Bool   `tfsdk:"smart"`
	Summary       types.String `tfsdk:"summary"`
	Items         types.List   `tfsdk:"items"`
}

func (d *PlaylistDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_playlist"
}

func (d *PlaylistDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Finds one playlist by its exact title (case doesn't matter), without managing it: " +
			"the token's own, or with `managed_user_id` a managed user's. " +
			"It's an error if nothing matches, or if more than one does. " +
			"To take a playlist over instead, import it into a `plex_playlist` resource.",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				MarkdownDescription: "The exact title, as Plex shows it.",
				Required:            true,
			},
			"managed_user_id": schema.StringAttribute{
				MarkdownDescription: "Look among this managed user's playlists instead (a Plex Home user id, " +
					"e.g. `plex_managed_user.kid.id`). They need a library shared with them first.",
				Optional: true,
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "The playlist's id. Import it with this id (or `<managed_user_id>:<id>`).",
				Computed:            true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "`video`, `audio` or `photo`.",
				Computed:            true,
			},
			"smart": schema.BoolAttribute{
				MarkdownDescription: "Whether Plex fills it from a filter.",
				Computed:            true,
			},
			"summary": schema.StringAttribute{
				MarkdownDescription: "Its description; empty if it has none.",
				Computed:            true,
			},
			"items": schema.ListAttribute{
				MarkdownDescription: "The rating keys of what's in it right now, in order.",
				ElementType:         types.StringType,
				Computed:            true,
			},
		},
	}
}

func (d *PlaylistDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*plexapi.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("expected *plexapi.Client, got %T", req.ProviderData))
		return
	}
	d.client = client
}

func (d *PlaylistDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m PlaylistDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, whose := d.client, "This account has"
	if !m.ManagedUserID.IsNull() {
		id, err := strconv.Atoi(m.ManagedUserID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Bad managed_user_id", fmt.Sprintf("%q is not a number.", m.ManagedUserID.ValueString()))
			return
		}
		c, err = d.client.AsManagedUser(ctx, id)
		if errors.Is(err, plexapi.ErrNoAccess) {
			err = fmt.Errorf("%w. Share a library with them first (plex_shared_user)", err)
		}
		if err != nil {
			resp.Diagnostics.AddError("Acting as the managed user", err.Error())
			return
		}
		whose = fmt.Sprintf("Managed user %d has", id)
	}
	title := m.Title.ValueString()
	all, err := c.ListPlaylists(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Listing playlists", err.Error())
		return
	}
	var found []plexapi.Playlist
	for _, p := range all {
		if strings.EqualFold(p.Title, title) {
			found = append(found, p)
		}
	}
	switch {
	case len(found) == 0:
		resp.Diagnostics.AddError("No such playlist",
			fmt.Sprintf("%s no playlist titled %q. The title must match exactly (case aside), punctuation included.", whose, title))
		return
	case len(found) > 1:
		keys := make([]string, len(found))
		for i, p := range found {
			keys[i] = p.RatingKey
		}
		resp.Diagnostics.AddError("More than one playlist matches",
			fmt.Sprintf("%s %d playlists titled %q (ids %s). Rename one in Plex, or use the id directly.",
				whose, len(found), title, strings.Join(keys, ", ")))
		return
	}
	p := found[0]
	entries, err := c.PlaylistEntries(ctx, p.RatingKey)
	if err != nil {
		resp.Diagnostics.AddError("Reading the playlist's items", err.Error())
		return
	}
	items := make([]string, len(entries))
	for i, e := range entries {
		items[i] = e.RatingKey
	}
	m.ID = types.StringValue(p.RatingKey)
	m.Type = types.StringValue(p.Type)
	m.Smart = types.BoolValue(p.Smart)
	m.Summary = types.StringValue(p.Summary)
	l, d2 := types.ListValueFrom(ctx, types.StringType, items)
	resp.Diagnostics.Append(d2...)
	m.Items = l
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
