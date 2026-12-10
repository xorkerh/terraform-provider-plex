// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var _ datasource.DataSourceWithConfigure = &ItemDataSource{}

func NewItemDataSource() datasource.DataSource { return &ItemDataSource{} }

// ItemDataSource finds one movie, show or artist by title:
// data "plex_item" "casino" { library_id = ..., title = "Casino Royale", year = 2006 }.
type ItemDataSource struct {
	client *plexapi.Client
}

type ItemDataSourceModel struct {
	LibraryID types.String `tfsdk:"library_id"`
	Title     types.String `tfsdk:"title"`
	Year      types.Int64  `tfsdk:"year"`
	ID        types.String `tfsdk:"id"`
	Type      types.String `tfsdk:"type"`
}

func (d *ItemDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_item"
}

func (d *ItemDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Finds one movie, show or artist in a library by its exact title (case doesn't matter), " +
			"so configs can say `data.plex_item.casino.id` instead of a bare rating key. " +
			"It's an error if nothing matches, or if more than one does (add `year`). " +
			"To list a whole library, use `plex_library_items`.",
		Attributes: map[string]schema.Attribute{
			"library_id": schema.StringAttribute{
				MarkdownDescription: "The library to look in, e.g. `plex_library.movies.id`.",
				Required:            true,
			},
			"title": schema.StringAttribute{
				MarkdownDescription: "The exact title, as Plex shows it.",
				Required:            true,
			},
			"year": schema.Int64Attribute{
				MarkdownDescription: "Release year. Only needed when two items share a title (remakes); " +
					"otherwise it's filled in.",
				Optional: true,
				Computed: true,
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "The item's rating key: what `plex_collection.items`, `plex_playlist.items` " +
					"and `plex_item_labels.item_id` take.",
				Computed: true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "`movie`, `show`, `artist`...",
				Computed:            true,
			},
		},
	}
}

func (d *ItemDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ItemDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m ItemDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	title, lib := m.Title.ValueString(), m.LibraryID.ValueString()
	found, err := d.client.FindItems(ctx, lib, title, int(m.Year.ValueInt64()))
	if err != nil {
		resp.Diagnostics.AddError("Looking up a Plex item", err.Error())
		return
	}
	switch {
	case len(found) == 0:
		what := fmt.Sprintf("%q", title)
		if !m.Year.IsNull() {
			what += fmt.Sprintf(" from %d", m.Year.ValueInt64())
		}
		resp.Diagnostics.AddError("No such item",
			fmt.Sprintf("Library %s has nothing titled %s. The title must match exactly (case aside), "+
				"punctuation included; plex_library_items lists every title.", lib, what))
		return
	case len(found) > 1:
		years := make([]string, len(found))
		for i, it := range found {
			years[i] = fmt.Sprint(it.Year)
		}
		resp.Diagnostics.AddError("More than one item matches",
			fmt.Sprintf("Library %s has %d items titled %q (years %s). Set year to pick one, or if they share a year too, take the id from plex_library_items.",
				lib, len(found), title, strings.Join(years, ", ")))
		return
	}
	m.ID = types.StringValue(found[0].RatingKey)
	m.Year = types.Int64Value(int64(found[0].Year))
	m.Type = types.StringValue(found[0].Type)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
