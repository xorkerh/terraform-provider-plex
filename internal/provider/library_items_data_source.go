// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var _ datasource.DataSourceWithConfigure = &LibraryItemsDataSource{}

// NewLibraryItemsDataSource is what provider.go registers.
func NewLibraryItemsDataSource() datasource.DataSource { return &LibraryItemsDataSource{} }

// LibraryItemsDataSource lists what's in one library, so collections can
// pick items by title instead of by raw rating key.
type LibraryItemsDataSource struct {
	client *plexapi.Client
}

type LibraryItemsDataSourceModel struct {
	LibraryID types.String `tfsdk:"library_id"`
	Items     []ItemModel  `tfsdk:"items"`
}

type ItemModel struct {
	ID    types.String `tfsdk:"id"`
	Title types.String `tfsdk:"title"`
	Year  types.Int64  `tfsdk:"year"`
	Type  types.String `tfsdk:"type"`
}

func (d *LibraryItemsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_library_items"
}

func (d *LibraryItemsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the movies, shows or artists in one library, with their ids. " +
			"Use it to fill a `plex_collection`'s `items` by title.",
		Attributes: map[string]schema.Attribute{
			"library_id": schema.StringAttribute{
				MarkdownDescription: "The library to list, e.g. `plex_library.movies.id`.",
				Required:            true,
			},
			"items": schema.ListNestedAttribute{
				MarkdownDescription: "Everything in the library, in Plex's order (by title).",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":    schema.StringAttribute{MarkdownDescription: "The item's rating key: what `plex_collection.items` and `plex_playlist.items` take.", Computed: true},
						"title": schema.StringAttribute{MarkdownDescription: "Title.", Computed: true},
						"year":  schema.Int64Attribute{MarkdownDescription: "Release year, or null if Plex doesn't know it.", Computed: true},
						"type":  schema.StringAttribute{MarkdownDescription: "`movie`, `show`, `artist`...", Computed: true},
					},
				},
			},
		},
	}
}

func (d *LibraryItemsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *LibraryItemsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m LibraryItemsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	items, err := d.client.ListItems(ctx, m.LibraryID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Listing library items", err.Error())
		return
	}
	m.Items = make([]ItemModel, 0, len(items))
	m.Items = []ItemModel{} // an empty list, not null, when there are none
	for _, it := range items {
		m.Items = append(m.Items, ItemModel{
			ID:    types.StringValue(it.RatingKey),
			Title: types.StringValue(it.Title),
			Year:  yearValue(it.Year),
			Type:  types.StringValue(it.Type),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// yearValue is null when Plex has no year, as plex_item reports it.
func yearValue(y int) types.Int64 {
	if y == 0 {
		return types.Int64Null()
	}
	return types.Int64Value(int64(y))
}
