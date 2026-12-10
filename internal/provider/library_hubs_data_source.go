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

var _ datasource.DataSource = &LibraryHubsDataSource{}

func NewLibraryHubsDataSource() datasource.DataSource { return &LibraryHubsDataSource{} }

// LibraryHubsDataSource lists a library's rows, to find the ids for
// plex_library_hubs.
type LibraryHubsDataSource struct {
	client *plexapi.Client
}

type LibraryHubsDataSourceModel struct {
	LibraryID types.String            `tfsdk:"library_id"`
	Rows      []hubRowDataSourceModel `tfsdk:"rows"`
}

type hubRowDataSourceModel struct {
	ID           types.String `tfsdk:"id"`
	Title        types.String `tfsdk:"title"`
	CollectionID types.String `tfsdk:"collection_id"`
	Recommended  types.Bool   `tfsdk:"recommended"`
	Home         types.Bool   `tfsdk:"home"`
	SharedHome   types.Bool   `tfsdk:"shared_home"`
}

func (d *LibraryHubsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_library_hubs"
}

func (d *LibraryHubsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All of a library's rows (Plex calls them hubs), hidden ones included, in Plex's order. " +
			"Use it to find the ids for `plex_library_hubs`.",
		Attributes: map[string]schema.Attribute{
			"library_id": schema.StringAttribute{MarkdownDescription: "The library.", Required: true},
			"rows": schema.ListNestedAttribute{
				MarkdownDescription: "The rows.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":            schema.StringAttribute{MarkdownDescription: "The row's id, e.g. `movie.recentlyadded`.", Computed: true},
					"title":         schema.StringAttribute{MarkdownDescription: "The name Plex shows.", Computed: true},
					"collection_id": schema.StringAttribute{MarkdownDescription: "The collection, for a collection's row; null otherwise.", Computed: true},
					"recommended":   schema.BoolAttribute{MarkdownDescription: "Shown in the library's Recommended tab.", Computed: true},
					"home":          schema.BoolAttribute{MarkdownDescription: "Shown on your Home screen.", Computed: true},
					"shared_home":   schema.BoolAttribute{MarkdownDescription: "Shown on the Home screen of people you share with.", Computed: true},
				}},
			},
		},
	}
}

func (d *LibraryHubsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *LibraryHubsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m LibraryHubsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	hubs, err := d.client.Hubs(ctx, m.LibraryID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading the library's rows", err.Error())
		return
	}
	m.Rows = []hubRowDataSourceModel{} // an empty list, not null, when there are none
	for _, h := range hubs {
		coll := types.StringNull()
		if c := plexapi.HubCollection(h.Identifier); c != "" {
			coll = types.StringValue(c)
		}
		m.Rows = append(m.Rows, hubRowDataSourceModel{ID: types.StringValue(h.Identifier), Title: types.StringValue(h.Title),
			CollectionID: coll, Recommended: types.BoolValue(h.Recommended), Home: types.BoolValue(h.OwnHome), SharedHome: types.BoolValue(h.SharedHome)})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
