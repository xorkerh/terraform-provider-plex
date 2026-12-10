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

var _ datasource.DataSourceWithConfigure = &LibrarySettingsDataSource{}

// NewLibrarySettingsDataSource is what provider.go registers.
func NewLibrarySettingsDataSource() datasource.DataSource { return &LibrarySettingsDataSource{} }

// LibrarySettingsDataSource lists one library's settings, so people can find
// the names and allowed values for plex_library's settings map.
type LibrarySettingsDataSource struct {
	client *plexapi.Client
}

type LibrarySettingsDataSourceModel struct {
	LibraryID types.String         `tfsdk:"library_id"`
	Settings  []LibrarySettingInfo `tfsdk:"settings"`
}

type LibrarySettingInfo struct {
	Name    types.String      `tfsdk:"name"`
	Label   types.String      `tfsdk:"label"`
	Summary types.String      `tfsdk:"summary"`
	Type    types.String      `tfsdk:"type"`
	Value   types.String      `tfsdk:"value"`
	Default types.String      `tfsdk:"default"`
	Choices map[string]string `tfsdk:"choices"`
}

func (d *LibrarySettingsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_library_settings"
}

func (d *LibrarySettingsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute {
		return schema.StringAttribute{MarkdownDescription: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists one library's settings with their current values, defaults and allowed values. " +
			"Use it to find the names for `plex_library`'s `settings`. Which settings exist depends on " +
			"the library's type and agent.",
		Attributes: map[string]schema.Attribute{
			"library_id": schema.StringAttribute{
				MarkdownDescription: "The library to list, e.g. `plex_library.movies.id`.",
				Required:            true,
			},
			"settings": schema.ListNestedAttribute{
				MarkdownDescription: "One entry per setting.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":    str("The name to use in `plex_library.settings` (case-sensitive)."),
						"label":   str("What the Plex web app calls it."),
						"summary": str("Plex's description of the setting."),
						"type":    str("`bool`, `int` or `text`."),
						"value":   str("Current value, in the form `plex_library.settings` expects."),
						"default": str("Plex's default value."),
						"choices": schema.MapAttribute{MarkdownDescription: "For pick-one settings, the allowed values, each mapped to the label Plex shows for it, e.g. `{ \"0\" = \"Never\", \"1\" = \"Daily\" }`; empty otherwise.", Computed: true, ElementType: types.StringType},
					},
				},
			},
		},
	}
}

func (d *LibrarySettingsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *LibrarySettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m LibrarySettingsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	prefs, err := d.client.ListLibraryPrefs(ctx, m.LibraryID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading library settings", err.Error())
		return
	}
	m.Settings = make([]LibrarySettingInfo, 0, len(prefs))
	m.Settings = []LibrarySettingInfo{} // an empty list, not null, when there are none
	for _, p := range prefs {
		m.Settings = append(m.Settings, LibrarySettingInfo{
			Name:    types.StringValue(p.ID),
			Label:   types.StringValue(p.Label),
			Summary: types.StringValue(p.Summary),
			Type:    types.StringValue(p.Type),
			Value:   types.StringValue(p.ValueString()),
			Default: types.StringValue(p.DefaultString()),
			Choices: p.ChoiceLabels(),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
