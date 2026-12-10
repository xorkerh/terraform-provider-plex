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

var _ datasource.DataSource = &ServerSettingsDataSource{}

// NewServerSettingsDataSource is what provider.go registers.
func NewServerSettingsDataSource() datasource.DataSource { return &ServerSettingsDataSource{} }

// ServerSettingsDataSource lists every server setting, mainly so people can
// find the exact names and allowed values to put in plex_server_settings.
type ServerSettingsDataSource struct {
	client *plexapi.Client
}

type ServerSettingsDataSourceModel struct {
	ID       types.String        `tfsdk:"id"`
	Settings []ServerSettingInfo `tfsdk:"settings"`
}

type ServerSettingInfo struct {
	Name     types.String      `tfsdk:"name"`
	Label    types.String      `tfsdk:"label"`
	Summary  types.String      `tfsdk:"summary"`
	Type     types.String      `tfsdk:"type"`
	Value    types.String      `tfsdk:"value"`
	Default  types.String      `tfsdk:"default"`
	Choices  map[string]string `tfsdk:"choices"`
	Group    types.String      `tfsdk:"group"`
	Hidden   types.Bool        `tfsdk:"hidden"`
	Advanced types.Bool        `tfsdk:"advanced"`
}

func (d *ServerSettingsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_settings"
}

func (d *ServerSettingsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute {
		return schema.StringAttribute{MarkdownDescription: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists every Plex server setting with its current value, default and allowed values. " +
			"Use it to find the names for the `plex_server_settings` resource.",
		Attributes: map[string]schema.Attribute{
			"id": str("The server's machine identifier."),
			"settings": schema.ListNestedAttribute{
				MarkdownDescription: "One entry per setting.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":     str("The name to use in `plex_server_settings` (case-sensitive)."),
						"label":    str("What the Plex web app calls it."),
						"summary":  str("Plex's description of the setting."),
						"type":     str("`bool`, `int`, `double` or `text`."),
						"value":    str("Current value, in the form `plex_server_settings` expects."),
						"default":  str("Plex's default value."),
						"choices":  schema.MapAttribute{MarkdownDescription: "For pick-one settings, the allowed values, each mapped to the label Plex shows for it, e.g. `{ \"0\" = \"Never\", \"1\" = \"Daily\" }`; empty otherwise.", Computed: true, ElementType: types.StringType},
						"group":    str("The settings page it appears on, e.g. `general`, `network`, `transcoder`."),
						"hidden":   schema.BoolAttribute{MarkdownDescription: "Not shown in the Plex web app.", Computed: true},
						"advanced": schema.BoolAttribute{MarkdownDescription: "Shown only under \"Show Advanced\".", Computed: true},
					},
				},
			},
		},
	}
}

func (d *ServerSettingsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ServerSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	srv, err := d.client.GetServer(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex server", err.Error())
		return
	}
	prefs, err := d.client.ListPrefs(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex settings", err.Error())
		return
	}
	state := ServerSettingsDataSourceModel{ID: types.StringValue(srv.MachineIdentifier)}
	state.Settings = []ServerSettingInfo{} // an empty list, not null, when there are none
	for _, p := range prefs {
		state.Settings = append(state.Settings, ServerSettingInfo{
			Name:     types.StringValue(p.ID),
			Label:    types.StringValue(p.Label),
			Summary:  types.StringValue(p.Summary),
			Type:     types.StringValue(p.Type),
			Value:    types.StringValue(p.ValueString()),
			Default:  types.StringValue(p.DefaultString()),
			Choices:  p.ChoiceLabels(),
			Group:    types.StringValue(p.Group),
			Hidden:   types.BoolValue(p.Hidden),
			Advanced: types.BoolValue(p.Advanced),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
