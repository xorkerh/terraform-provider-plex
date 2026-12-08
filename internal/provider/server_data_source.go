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

var _ datasource.DataSource = &ServerDataSource{}

func NewServerDataSource() datasource.DataSource { return &ServerDataSource{} }

// ServerDataSource reads the server's identity, as in: data "plex_server" "this" {}.
type ServerDataSource struct {
	client *plexapi.Client
}

type ServerDataSourceModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	MachineIdentifier types.String `tfsdk:"machine_identifier"`
	Version           types.String `tfsdk:"version"`
	Platform          types.String `tfsdk:"platform"`
	PlatformVersion   types.String `tfsdk:"platform_version"`
}

func (d *ServerDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server"
}

func (d *ServerDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Identity and version of the configured Plex Media Server.",
		Attributes: map[string]schema.Attribute{
			"id":                 computed("Same as `machine_identifier`."),
			"name":               computed("Friendly name shown in Plex apps."),
			"machine_identifier": computed("The server's unique ID."),
			"version":            computed("Plex Media Server version."),
			"platform":           computed("Operating system, e.g. `Linux`."),
			"platform_version":   computed("Operating system version."),
		},
	}
}

func (d *ServerDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return // provider not configured yet (validation pass)
	}
	client, ok := req.ProviderData.(*plexapi.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("expected *plexapi.Client, got %T", req.ProviderData))
		return
	}
	d.client = client
}

func (d *ServerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	s, err := d.client.GetServer(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex server", err.Error())
		return
	}
	state := ServerDataSourceModel{
		ID:                types.StringValue(s.MachineIdentifier),
		Name:              types.StringValue(s.FriendlyName),
		MachineIdentifier: types.StringValue(s.MachineIdentifier),
		Version:           types.StringValue(s.Version),
		Platform:          types.StringValue(s.Platform),
		PlatformVersion:   types.StringValue(s.PlatformVersion),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
