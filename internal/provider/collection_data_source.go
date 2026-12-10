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

var _ datasource.DataSourceWithConfigure = &CollectionDataSource{}

func NewCollectionDataSource() datasource.DataSource { return &CollectionDataSource{} }

// CollectionDataSource finds an existing collection by title, typically one
// Plex or another tool made, so a config can point at it without managing it.
type CollectionDataSource struct {
	client *plexapi.Client
}

type CollectionDataSourceModel struct {
	LibraryID types.String `tfsdk:"library_id"`
	Title     types.String `tfsdk:"title"`
	ID        types.String `tfsdk:"id"`
	Smart     types.Bool   `tfsdk:"smart"`
	Summary   types.String `tfsdk:"summary"`
	Items     types.List   `tfsdk:"items"`
}

func (d *CollectionDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_collection"
}

func (d *CollectionDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Finds one collection in a library by its exact title (case doesn't matter), " +
			"without managing it. It's an error if nothing matches, or if more than one does. " +
			"To take a collection over instead, import it into a `plex_collection` resource.",
		Attributes: map[string]schema.Attribute{
			"library_id": schema.StringAttribute{
				MarkdownDescription: "The library to look in, e.g. `plex_library.movies.id`.",
				Required:            true,
			},
			"title": schema.StringAttribute{
				MarkdownDescription: "The exact title, as Plex shows it.",
				Required:            true,
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "The collection's rating key: what `plex_library_hubs` rows take as " +
					"`collection_id`, and the id to import it by.",
				Computed: true,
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
				MarkdownDescription: "The rating keys of what's in it right now, smart or not.",
				ElementType:         types.StringType,
				Computed:            true,
			},
		},
	}
}

func (d *CollectionDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *CollectionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m CollectionDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	title, lib := m.Title.ValueString(), m.LibraryID.ValueString()
	all, err := d.client.ListCollections(ctx, lib)
	if err != nil {
		resp.Diagnostics.AddError("Listing collections", err.Error())
		return
	}
	var found []plexapi.Collection
	for _, c := range all {
		if strings.EqualFold(c.Title, title) {
			found = append(found, c)
		}
	}
	switch {
	case len(found) == 0:
		resp.Diagnostics.AddError("No such collection",
			fmt.Sprintf("Library %s has no collection titled %q. The title must match exactly (case aside), punctuation included.", lib, title))
		return
	case len(found) > 1:
		keys := make([]string, len(found))
		for i, c := range found {
			keys[i] = c.RatingKey
		}
		resp.Diagnostics.AddError("More than one collection matches",
			fmt.Sprintf("Library %s has %d collections titled %q (ids %s). Rename one in Plex, or use the id directly.",
				lib, len(found), title, strings.Join(keys, ", ")))
		return
	}
	c := found[0]
	items, err := d.client.CollectionItems(ctx, c.RatingKey)
	if err != nil {
		resp.Diagnostics.AddError("Reading the collection's items", err.Error())
		return
	}
	m.ID = types.StringValue(c.RatingKey)
	m.Smart = types.BoolValue(c.Smart == "1")
	m.Summary = types.StringValue(c.Summary)
	l, d2 := types.ListValueFrom(ctx, types.StringType, items)
	resp.Diagnostics.Append(d2...)
	m.Items = l
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
