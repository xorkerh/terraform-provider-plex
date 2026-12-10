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

// Compile-time check: if LibrariesDataSource is missing a method that
// datasource.DataSource requires, the build fails right here.
var _ datasource.DataSource = &LibrariesDataSource{}

// NewLibrariesDataSource is what provider.go registers (step 3).
func NewLibrariesDataSource() datasource.DataSource { return &LibrariesDataSource{} }

// LibrariesDataSource lists every library, as in: data "plex_libraries" "all" {}.
type LibrariesDataSource struct {
	client *plexapi.Client // filled in by Configure
}

// LibrariesDataSourceModel is the whole data source as Terraform sees it.
// The tfsdk tags must match the attribute names in Schema exactly.
type LibrariesDataSourceModel struct {
	ID        types.String   `tfsdk:"id"`
	Libraries []LibraryModel `tfsdk:"libraries"`
}

// LibraryModel is ONE entry in the libraries list.
type LibraryModel struct {
	Key       types.String   `tfsdk:"id"`
	Title     types.String   `tfsdk:"title"`
	Type      types.String   `tfsdk:"type"`
	Agent     types.String   `tfsdk:"agent"`
	Scanner   types.String   `tfsdk:"scanner"`
	Language  types.String   `tfsdk:"language"`
	UUID      types.String   `tfsdk:"uuid"`
	Locations []types.String `tfsdk:"locations"`
}

// Metadata names it: provider name "plex" + "_libraries" = plex_libraries.
func (d *LibrariesDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_libraries"
}

// Schema describes the shape to Terraform. Everything is Computed: the user
// never sets these, Plex does.
func (d *LibrariesDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists every library section on the server.",
		Attributes: map[string]schema.Attribute{
			"id": computed("Fixed placeholder; data sources need an id."),

			// The new idea: a LIST of OBJECTS. NestedObject says what each
			// object in the list looks like.
			"libraries": schema.ListNestedAttribute{
				MarkdownDescription: "One entry per library.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":       computed("The library's id (section key), as `plex_library` and `library_id` use it. (Called `key` before v0.9.0.)"),
						"title":    computed("Library name, e.g. `Movies`."),
						"type":     computed("`movie`, `show`, `artist` or `photo`."),
						"agent":    computed("Metadata agent."),
						"scanner":  computed("Scanner."),
						"language": computed("Metadata language."),
						"uuid":     computed("Library UUID."),
						// A plain list of strings: the library's folders.
						"locations": schema.ListAttribute{
							MarkdownDescription: "Folders this library scans.",
							Computed:            true,
							ElementType:         types.StringType,
						},
					},
				},
			},
		},
	}
}

// Configure grabs the API client the provider built. Same as plex_server.
func (d *LibrariesDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// Read does the work: ask Plex, convert each library to a LibraryModel,
// hand the result to Terraform.
func (d *LibrariesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	libs, err := d.client.ListLibraries(ctx) // your step 1 code
	if err != nil {
		resp.Diagnostics.AddError("Listing Plex libraries", err.Error())
		return
	}

	state := LibrariesDataSourceModel{ID: types.StringValue("libraries")}
	state.Libraries = []LibraryModel{} // an empty list, not null, when there are none
	for _, l := range libs {           // "for each library l in libs"
		var locs []types.String
		for _, loc := range l.Locations {
			locs = append(locs, types.StringValue(loc.Path))
		}
		state.Libraries = append(state.Libraries, LibraryModel{
			Key:       types.StringValue(l.Key),
			Title:     types.StringValue(l.Title),
			Type:      types.StringValue(l.Type),
			Agent:     types.StringValue(l.Agent),
			Scanner:   types.StringValue(l.Scanner),
			Language:  types.StringValue(l.Language),
			UUID:      types.StringValue(l.UUID),
			Locations: locs,
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
